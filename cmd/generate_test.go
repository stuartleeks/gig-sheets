package cmd

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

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
	config := &Config{Songs: []Song{{Nickname: "song1", Image: "sheet.png"}}}
	render := func(annotated bool) string {
		outputPath := filepath.Join(dir, "sheet.pdf")
		if err := generatePDF(config, newGig(annotated), outputPath, dir, "test.yaml", 5, ""); err != nil {
			t.Fatalf("generate PDF: %v", err)
		}
		data, err := os.ReadFile(outputPath)
		if err != nil {
			t.Fatalf("read generated PDF: %v", err)
		}
		var content strings.Builder
		streams := regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`).FindAllSubmatch(data, -1)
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
			content.Write(decoded)
		}
		return content.String()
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
