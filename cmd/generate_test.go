package cmd

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jung-kurt/gofpdf"
	"gopkg.in/yaml.v3"
)

func TestLoadGigSongAnnotations(t *testing.T) {
	const gigYAML = `
name: Sample
sets:
  - name: Set 1
    songs:
      - song: song1#v2
        annotations:
          - "V:Ruth"
      - group:
          songs:
            - song2
            - song: song3
              annotations: ["V:Stuart", "Capo 2"]
      - group: ["legacy-song"]
`

	var gig Gig
	if err := yaml.Unmarshal([]byte(gigYAML), &gig); err != nil {
		t.Fatalf("unmarshal gig: %v", err)
	}

	songs := gig.Sets[0].Songs
	if got := songs[0].Song; got != "song1#v2" {
		t.Fatalf("standalone song = %q, want song1#v2", got)
	}
	if got := strings.Join(songs[0].Annotations, ","); got != "V:Ruth" {
		t.Fatalf("standalone annotations = %q, want V:Ruth", got)
	}

	groupSongs := songs[1].Group.Songs
	if got := groupSongs[0].Song; got != "song2" {
		t.Fatalf("first group song = %q, want song2", got)
	}
	if got := strings.Join(groupSongs[1].Annotations, ","); got != "V:Stuart,Capo 2" {
		t.Fatalf("group annotations = %q, want V:Stuart,Capo 2", got)
	}
	if got := songs[2].Group.Songs[0].Song; got != "legacy-song" {
		t.Fatalf("legacy group song = %q, want legacy-song", got)
	}
}

func TestGenerateJSONSchemaIncludesAnnotations(t *testing.T) {
	schema, err := generateJSONSchema(&Config{Songs: []Song{{Nickname: "song1"}}})
	if err != nil {
		t.Fatalf("generate schema: %v", err)
	}

	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	if !strings.Contains(string(data), `"annotations"`) {
		t.Fatal("schema does not include annotations")
	}
}

func TestGeneratePDFWithSongAnnotations(t *testing.T) {
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "sheet.png")
	imageFile, err := os.Create(imagePath)
	if err != nil {
		t.Fatalf("create image: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 900, 140))
	for y := 0; y < 140; y++ {
		for x := 0; x < 900; x++ {
			img.Set(x, y, color.Black)
		}
	}
	if err := png.Encode(imageFile, img); err != nil {
		t.Fatalf("encode image: %v", err)
	}
	if err := imageFile.Close(); err != nil {
		t.Fatalf("close image: %v", err)
	}

	newGig := func(annotated bool) *Gig {
		song := SetSongItem{Song: "song1"}
		groupSong := SetSongItem{Song: "song1"}
		if annotated {
			song.Annotations = []string{"V:Ruth"}
			groupSong.Annotations = []string{"V:Stuart", "Capo 2"}
		}
		return &Gig{
			Name: "Sample",
			Sets: []Set{{
				Name: "Set 1",
				Songs: []SetSongItem{song, {Group: &SongGroup{
					Songs: []SetSongItem{groupSong}, MarginColour: "#2ECC71",
				}}},
			}},
		}
	}
	config := &Config{Songs: []Song{{Nickname: "song1", Image: "sheet.png", SetlistNotes: []string{"Use OD pedal"}}}}
	render := func(annotated bool) string {
		outputPath := filepath.Join(dir, "sheet.pdf")
		if err := generatePDF(config, newGig(annotated), outputPath, dir, "test.yaml", 5, "", nil); err != nil {
			t.Fatalf("generate PDF: %v", err)
		}
		data, err := os.ReadFile(outputPath)
		if err != nil {
			t.Fatalf("read generated PDF: %v", err)
		}
		streams := pdfStreams(t, data)
		for _, stream := range streams {
			if strings.Contains(stream, " Do ") && strings.Contains(stream, "Use OD pedal") {
				t.Error("config setlist notes leaked onto image song sheets")
			}
			if strings.Contains(stream, " Do ") && strings.Contains(stream, "1.000 1.000 0.000 rg") {
				t.Error("floor setlist highlighting leaked onto image song sheets")
			}
		}
		content := strings.Join(streams, "\n")
		if got := strings.Count(content, "Use OD pedal"); got != 2 {
			t.Errorf("config notes appear %d times, want once per floor setlist song", got)
		}
		return content
	}
	plain, annotated := render(false), render(true)
	imagePlacement := regexp.MustCompile(`q ([0-9.]+) 0 0 [0-9.]+ ([0-9.]+) [0-9.]+ cm /I[^ ]+ Do Q`)
	plainImages := imagePlacement.FindAllStringSubmatch(plain, -1)
	annotatedImages := imagePlacement.FindAllStringSubmatch(annotated, -1)
	if len(plainImages) != 2 || len(annotatedImages) != 2 {
		t.Fatalf("expected two images in each PDF; got %d and %d", len(plainImages), len(annotatedImages))
	}
	for i := range plainImages {
		if !reflect.DeepEqual(plainImages[i][1:], annotatedImages[i][1:]) {
			t.Errorf("image %d width or left position changed: %v vs %v", i, plainImages[i][1:], annotatedImages[i][1:])
		}
	}
	for _, text := range []string{"(V:Ruth)", "(V:Stuart / Capo 2)"} {
		if !strings.Contains(annotated, text) {
			t.Errorf("PDF missing annotation %s", text)
		}
	}
	if got := strings.Count(annotated, "0.00000 -1.00000 1.00000 0.00000"); got != 2 {
		t.Errorf("expected two rotated annotations, got %d", got)
	}
	if !strings.Contains(annotated, "22.68 ") {
		t.Error("PDF missing group band in original left margin")
	}
}

func pdfStreams(t *testing.T, data []byte) []string {
	t.Helper()
	var content []string
	streams := regexp.MustCompile(`(?s)stream\r?\n(.*?)\nendstream`).FindAllSubmatch(data, -1)
	for _, stream := range streams {
		reader, err := zlib.NewReader(bytes.NewReader(stream[1]))
		if err != nil {
			continue
		}
		decoded, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("decode PDF stream: %v", err)
		}
		if err := reader.Close(); err != nil {
			t.Fatalf("close PDF stream: %v", err)
		}
		content = append(content, string(decoded))
	}
	return content
}

func TestGeneratePDFFloorSetlists(t *testing.T) {
	for _, setting := range []string{"", "generateSetlist: true", "generateSetlist: false"} {
		t.Run(setting, func(t *testing.T) {
			gigYAML := fmt.Sprintf(`
name: Floor test
sets:
  - name: First set
    %s
    songs:
      - song: Opening#v2
        annotations: ["V:Ruth"]
      - group:
          songs:
            - song: Middle
              annotations: ["V:Stuart", "Capo 2"]
      - group: ["Closing"]
  - name: Second set
    generateSetlist: false
    songs: ["Encore"]
`, setting)
			var gig Gig
			if err := yaml.Unmarshal([]byte(gigYAML), &gig); err != nil {
				t.Fatalf("unmarshal gig: %v", err)
			}
			var config Config
			if err := yaml.Unmarshal([]byte(`
songs:
  - nickname: Opening
    title: Overture
    setlistNotes: ["OD"]
  - nickname: Middle
    setlistNotes: ["Clean"]
  - nickname: Closing
    title: " "
    setlistNotes: ["Use OD pedal", "Boost solo"]
`), &config); err != nil {
				t.Fatalf("unmarshal config: %v", err)
			}
			path := filepath.Join(t.TempDir(), "gig.pdf")
			if err := generatePDF(&config, &gig, path, "", "test.yaml", 5, "", nil); err != nil {
				t.Fatalf("generate PDF: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read PDF: %v", err)
			}
			wantPages := 3
			if setting == "generateSetlist: false" {
				wantPages = 2
			}
			if got := len(regexp.MustCompile(`/Type /Page\b`).FindAll(data, -1)); got != wantPages {
				t.Fatalf("page count = %d, want %d", got, wantPages)
			}
			streams := pdfStreams(t, data)
			if len(streams) != wantPages {
				t.Fatalf("page stream count = %d, want %d", len(streams), wantPages)
			}
			if wantPages == 2 {
				return
			}
			setlist := streams[2]
			lastIndex := -1
			for _, text := range []string{"(First set)", "(Overture)", "(OD / V:Ruth)", "(Middle)", "(Clean / V:Stuart / Capo 2)", "(Closing)", "(Use OD pedal / Boost solo)"} {
				index := strings.Index(setlist, text)
				if index <= lastIndex {
					t.Errorf("missing or out-of-order text %s", text)
				}
				lastIndex = index
			}
			for _, unwanted := range []string{"#v2", "(Opening)", "(Encore)", " Do ", "ERROR:", "0.00000 -1.00000"} {
				if strings.Contains(setlist, unwanted) {
					t.Errorf("setlist contains unwanted content %q", unwanted)
				}
			}
			if !strings.Contains(setlist, "48.00 Tf") {
				t.Error("short setlist does not use large song text")
			}
			if !strings.Contains(setlist, "1.000 1.000 0.000 rg") || strings.Count(setlist, "re f") != 3 {
				t.Error("expected yellow backgrounds for the three note blocks only")
			}
			for _, pair := range [][2]string{{"Overture", "OD / V:Ruth"}, {"Middle", "Clean / V:Stuart / Capo 2"}, {"Closing", "Use OD pedal / Boost solo"}} {
				titleX, titleY := pdfTextPosition(t, setlist, pair[0])
				noteX, noteY := pdfTextPosition(t, setlist, pair[1])
				if noteX <= titleX || math.Abs(noteY-titleY) > 0.02 {
					t.Errorf("annotation %q at (%.2f, %.2f) is not beside title at (%.2f, %.2f)", pair[1], noteX, noteY, titleX, titleY)
				}
			}
		})
	}
}

func pdfTextPosition(t *testing.T, content, text string) (float64, float64) {
	t.Helper()
	pattern := `([0-9.]+) ([0-9.]+) Td \(` + regexp.QuoteMeta(text) + `\)`
	match := regexp.MustCompile(pattern).FindStringSubmatch(content)
	if len(match) != 3 {
		t.Fatalf("PDF missing positioned text %q", text)
	}
	x, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		t.Fatalf("parse text X: %v", err)
	}
	y, err := strconv.ParseFloat(match[2], 64)
	if err != nil {
		t.Fatalf("parse text Y: %v", err)
	}
	return x, y
}

func TestFloorSetlistWrapsAnnotationsBesideTitle(t *testing.T) {
	set := Set{
		Name: "Wrapped annotations",
		Songs: []SetSongItem{
			{Song: "Opening", Annotations: []string{"FirstNote " + strings.Repeat("Long annotation ", 10) + "\nLastNote"}},
			{Song: "Closing"},
		},
	}
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPage()
	renderSetlist(pdf, set, nil, SetlistConfig{}, 10, 15)
	var output bytes.Buffer
	if err := pdf.Output(&output); err != nil {
		t.Fatalf("output PDF: %v", err)
	}
	content := strings.Join(pdfStreams(t, output.Bytes()), "\n")
	titleX, titleY := pdfTextPosition(t, content, "Opening")
	_, closingY := pdfTextPosition(t, content, "Closing")
	lines := regexp.MustCompile(`([0-9.]+) ([0-9.]+) Td \(([^)]*)\)`).FindAllStringSubmatch(content, -1)
	highlights := regexp.MustCompile(`([0-9.]+) ([0-9.]+) ([0-9.]+) (-[0-9.]+) re f`).FindAllStringSubmatch(content, -1)
	font := regexp.MustCompile(`/F\S+ ([0-9.]+) Tf`).FindStringSubmatch(content)
	if len(font) != 2 {
		t.Fatal("PDF missing set heading font")
	}
	noteFontSize, _ := strconv.ParseFloat(font[1], 64)
	pdf.SetFont("Arial", "", noteFontSize)
	noteLines := 0
	for _, line := range lines {
		x, _ := strconv.ParseFloat(line[1], 64)
		y, _ := strconv.ParseFloat(line[2], 64)
		if x <= titleX {
			continue
		}
		noteLines++
		if y > titleY+0.02 || y <= closingY {
			t.Errorf("wrapped annotation at Y %.2f is outside its song row (%.2f to %.2f)", y, titleY, closingY)
		}
		if noteLines == 1 && (math.Abs(y-titleY) > 0.02 || !strings.HasPrefix(line[3], "FirstNote")) {
			t.Error("first wrapped annotation line is not aligned with its title")
		}
		if noteLines <= len(highlights) {
			highlight := highlights[noteLines-1]
			highlightX, _ := strconv.ParseFloat(highlight[1], 64)
			highlightY, _ := strconv.ParseFloat(highlight[2], 64)
			highlightWidth, _ := strconv.ParseFloat(highlight[3], 64)
			highlightHeight, _ := strconv.ParseFloat(highlight[4], 64)
			padding := 0.5 * 72 / 25.4
			wantWidth := pdf.GetStringWidth(line[3])*72/25.4 + 2*padding
			wantHeight := noteFontSize + 2*padding
			if math.Abs(highlightX-(x-padding)) > 0.02 || math.Abs(highlightY-(y+0.8*noteFontSize+padding)) > 0.02 ||
				math.Abs(highlightWidth-wantWidth) > 0.1 || math.Abs(-highlightHeight-wantHeight) > 0.02 {
				t.Errorf("highlight does not have even padding around text %q: X %.2f, width %.2f, height %.2f; want X %.2f, width %.2f, height %.2f",
					line[3], highlightX, highlightWidth, -highlightHeight, x-padding, wantWidth, wantHeight)
			}
		}
	}
	if noteLines < 2 || !strings.Contains(content, "LastNote") {
		t.Error("long annotation did not wrap completely beside its title")
	}
	if !strings.Contains(content, "1.000 1.000 0.000 rg") || len(highlights) != noteLines {
		t.Error("expected a yellow background for each wrapped annotation line, and none for titles")
	}
}

func TestFloorSetlistFitsOnePage(t *testing.T) {
	set := Set{Name: "Long set"}
	for i := 0; i < 50; i++ {
		set.Songs = append(set.Songs, SetSongItem{
			Song:        fmt.Sprintf("Song %d with a very long title that needs to wrap across the page", i),
			Annotations: []string{strings.Repeat("Long annotation ", 8), "Capo 2"},
		})
	}
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPage()
	renderSetlist(pdf, set, nil, SetlistConfig{}, 10, 15)
	if err := pdf.Error(); err != nil {
		t.Fatalf("render setlist: %v", err)
	}
	if pdf.PageNo() != 1 {
		t.Fatalf("setlist spans %d pages", pdf.PageNo())
	}
	_, height := pdf.GetPageSize()
	if pdf.GetY() > height-15-10 {
		t.Errorf("setlist bottom = %.2f, exceeds usable page height %.2f", pdf.GetY(), height-15-10)
	}
	var output bytes.Buffer
	if err := pdf.Output(&output); err != nil {
		t.Fatalf("output PDF: %v", err)
	}
	content := strings.Join(pdfStreams(t, output.Bytes()), "\n")
	if !strings.Contains(content, "Song 49") || strings.Count(content, "Capo 2") != 50 {
		t.Error("crowded setlist lost songs or annotations")
	}
}

func TestFloorSetlistPrefersReadableUnwrappedTitles(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		notes   string
		wrap    bool
		minSize float64
		maxSize float64
	}{
		{name: "short title", title: "Dancing", notes: "V:Ruth", minSize: 48, maxSize: 48},
		{name: "longer title with annotation", title: "Dancing in the Moonlight", notes: "V:Ruth", minSize: 32, maxSize: 47},
		{name: "long unbroken title", title: strings.Repeat("W", 17), minSize: 32, maxSize: 47},
		{name: "wrap rather than tiny text", title: "I Still Haven't Found What I'm Looking For", notes: "Capo 2", wrap: true, minSize: 48, maxSize: 48},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := Set{Name: "Sizing", Songs: []SetSongItem{
				{Song: "Short song"},
				{Song: "long", Annotations: []string{tt.notes}},
			}}
			pdf := gofpdf.New("P", "mm", "A4", "")
			pdf.SetAutoPageBreak(false, 0)
			pdf.AddPage()
			renderSetlist(pdf, set, map[string]Song{"long": {Title: tt.title}}, SetlistConfig{}, 10, 15)
			var output bytes.Buffer
			if err := pdf.Output(&output); err != nil {
				t.Fatalf("output PDF: %v", err)
			}
			content := strings.Join(pdfStreams(t, output.Bytes()), "\n")
			titleX, _ := pdfTextPosition(t, content, "Short song")
			tokens := regexp.MustCompile(`/F\S+ ([0-9.]+) Tf|([0-9.]+) ([0-9.]+) Td \(([^)]*)\)`).FindAllStringSubmatch(content, -1)
			fontSize, songSize := 0.0, 0.0
			songLines := 0
			for _, token := range tokens {
				if token[1] != "" {
					fontSize, _ = strconv.ParseFloat(token[1], 64)
					continue
				}
				x, _ := strconv.ParseFloat(token[2], 64)
				if math.Abs(x-titleX) > 0.02 || token[4] == set.Name {
					continue
				}
				if songLines == 0 {
					songSize = fontSize
				}
				if fontSize != songSize {
					t.Errorf("song line %q uses %.2f pt, want common size %.2f", token[4], fontSize, songSize)
				}
				songLines++
			}
			if songSize < tt.minSize || songSize > tt.maxSize {
				t.Errorf("song size = %.2f, want %.2f to %.2f", songSize, tt.minSize, tt.maxSize)
			}
			if tt.wrap {
				if songLines <= 2 {
					t.Error("long title did not wrap at a readable size")
				}
			} else {
				if songLines != 2 {
					t.Errorf("got %d song lines, want two unwrapped titles", songLines)
				}
				pdfTextPosition(t, content, tt.title)
				if tt.notes != "" {
					_, titleY := pdfTextPosition(t, content, tt.title)
					_, noteY := pdfTextPosition(t, content, tt.notes)
					if math.Abs(titleY-noteY) > 0.02 {
						t.Error("annotation wrapped instead of staying beside its title")
					}
				}
			}
		})
	}
}

func TestGeneratePDFSetlistSettings(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		padding  float64
		fontSize float64
	}{
		{name: "missing setlist uses defaults", padding: 0.5, fontSize: 33},
		{name: "empty setlist uses defaults", settings: "setlist: {}\n", padding: 0.5, fontSize: 33},
		{name: "padding only keeps default minimum", settings: "setlist:\n  highlightPadding: 1.25\n", padding: 1.25, fontSize: 33},
		{name: "minimum only keeps default padding", settings: "setlist:\n  minFontSize: 34.5\n", padding: 0.5, fontSize: 48},
		{name: "larger padding and higher minimum", settings: "setlist:\n  highlightPadding: 1.25\n  minFontSize: 34.5\n", padding: 1.25, fontSize: 48},
		{name: "zero padding and fractional minimum", settings: "setlist:\n  highlightPadding: 0\n  minFontSize: 33.1\n", padding: 0, fontSize: 33.1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(configPath, []byte(tt.settings+"songs: []\n"), 0600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			config, err := loadConfig(configPath)
			if err != nil {
				t.Fatalf("load config: %v", err)
			}
			gig := &Gig{Name: "Settings", Sets: []Set{{Name: "Set", Songs: []SetSongItem{
				{Song: strings.Repeat("W", 17)},
				{Song: "Short song", Annotations: []string{"OD"}},
			}}}}
			path := filepath.Join(dir, "settings.pdf")
			if err := generatePDF(config, gig, path, dir, "test.yaml", 5, "", nil); err != nil {
				t.Fatalf("generate PDF: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read PDF: %v", err)
			}
			streams := pdfStreams(t, data)
			if len(streams) == 0 {
				t.Fatal("PDF contains no streams")
			}
			setlist := streams[len(streams)-1]
			fontSize := 0.0
			foundSong := false
			for _, token := range regexp.MustCompile(`/F\S+ ([0-9.]+) Tf|\(Short song\)`).FindAllStringSubmatch(setlist, -1) {
				if token[1] != "" {
					fontSize, _ = strconv.ParseFloat(token[1], 64)
				} else {
					foundSong = true
					break
				}
			}
			if !foundSong || math.Abs(fontSize-tt.fontSize) > 0.01 {
				t.Errorf("song font size = %.2f (found: %v), want %.2f", fontSize, foundSong, tt.fontSize)
			}
			highlight := regexp.MustCompile(`([0-9.]+) ([0-9.]+) ([0-9.]+) (-[0-9.]+) re f`).FindStringSubmatch(setlist)
			if len(highlight) != 5 {
				t.Fatal("PDF missing note highlight")
			}
			x, _ := strconv.ParseFloat(highlight[1], 64)
			width, _ := strconv.ParseFloat(highlight[3], 64)
			height, _ := strconv.ParseFloat(highlight[4], 64)
			textX, _ := pdfTextPosition(t, setlist, "OD")
			measure := gofpdf.New("P", "mm", "A4", "")
			measure.SetFont("Arial", "", tt.fontSize*0.6)
			padding := tt.padding * 72 / 25.4
			wantWidth := measure.GetStringWidth("OD")*72/25.4 + 2*padding
			wantHeight := tt.fontSize*0.6 + 2*padding
			if math.Abs(x-(textX-padding)) > 0.02 || math.Abs(width-wantWidth) > 0.02 || math.Abs(-height-wantHeight) > 0.02 {
				t.Errorf("highlight does not use configured padding %.2f mm: X %.2f, width %.2f, height %.2f", tt.padding, x, width, -height)
			}
		})
	}
}

func TestLoadConfigRejectsInvalidSetlistSettings(t *testing.T) {
	for _, setting := range []string{
		"highlightPadding: -0.5",
		"highlightPadding: .nan",
		"highlightPadding: .inf",
		"minFontSize: 0",
		"minFontSize: -1",
		"minFontSize: 49",
		"minFontSize: .nan",
		"minFontSize: .inf",
	} {
		t.Run(setting, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte("setlist:\n  "+setting+"\n"), 0600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			if _, err := loadConfig(path); err == nil || !strings.Contains(err.Error(), strings.SplitN(setting, ":", 2)[0]) {
				t.Fatalf("load config error = %v, want error naming invalid setting", err)
			}
		})
	}
}

func TestGenerateJSONSchemaIncludesSetlistOption(t *testing.T) {
	schema, err := generateJSONSchema(&Config{})
	if err != nil {
		t.Fatalf("generate schema: %v", err)
	}
	sets := schema.Properties["sets"].(map[string]interface{})
	set := sets["items"].(map[string]interface{})
	properties := set["properties"].(map[string]interface{})
	option, ok := properties["generateSetlist"].(map[string]interface{})
	if !ok || option["type"] != "boolean" || option["default"] != true {
		t.Fatalf("setlist schema option = %v, want boolean with default true", option)
	}
}

func TestImageCacheProcessesEachImageOnce(t *testing.T) {
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "song.png")
	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	for x := 0; x < 20; x++ {
		for y := 0; y < 20; y++ {
			img.Set(x, y, color.White)
		}
	}
	img.Set(5, 5, color.Black)
	img.Set(9, 12, color.Black)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imagePath, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	cache := newImageCache()
	first := cache.get(imagePath, "song")
	if first.err != nil {
		t.Fatalf("unexpected error: %v", first.err)
	}
	cropped, err := png.Decode(bytes.NewReader(first.data))
	if err != nil {
		t.Fatal(err)
	}
	if got := cropped.Bounds().Size(); got != (image.Point{X: 5, Y: 8}) {
		t.Fatalf("cropped size = %v, want 5x8", got)
	}

	// A second lookup must be served from the cache rather than re-reading the file.
	if err := os.Remove(imagePath); err != nil {
		t.Fatal(err)
	}
	second := cache.get(imagePath, "song")
	if second.err != nil || !bytes.Equal(first.data, second.data) {
		t.Fatalf("expected cached result, got err=%v", second.err)
	}
}
