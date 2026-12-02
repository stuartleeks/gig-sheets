# Gigsheets CLI

A command-line tool for generating PDF song sheets from YAML configuration files.

## Overview

Gigsheets reads two YAML files:
- **Config file**: Maps song nicknames to image file paths
- **Gig file**: Defines sets of songs for a performance

It then generates a PDF containing all the song sheets, organized by sets, followed by printable floor setlists.

## Installation

### Prerequisites
- Go 1.25.1 or later

### From Source
1. Clone this repository
2. Build the CLI:
   ```bash
   go build -o gigsheets
   ```

### From GitHub Releases
Download the latest pre-built binary from the [Releases page](../../releases) for your platform.


## Installation

Head to the [latest release page](https://github.com/stuartleeks/gig-sheets/releases/latest) and download the archive for your platform.

Extract `gigsheets` from the archive and place in a folder in your `PATH`.

Or if you just don't care and are happy to run random scripts from the internet:

```bash
export OS=linux # also darwin
export ARCH=amd64 # also 386
wget https://raw.githubusercontent.com/stuartleeks/gig-sheets/main/scripts/install.sh
chmod +x install.sh
sudo -E ./install.sh
```

## Enabling bash completion

To enable bash completion, add the following to you `~/.bashrc` file:

```bash
source <(gigsheets completion bash)
```

## Usage

### Basic Usage

Generate PDFs from all gig files in the configured gigs folder:

```bash
./gigsheets generate --config config.yaml
```

### Watch Mode

Automatically regenerate PDFs when config or gig files change:

```bash
./gigsheets generate --config config.yaml --watch
```

This is particularly useful during development - the tool will monitor your config file and all gig files, regenerating PDFs automatically whenever you save changes.

### Command Options

#### generate

- `--config, -c`: Path to config YAML file (default: "config.yaml")
- `--output, -o`: Override output folder path from config file (can be absolute or relative to config file)
- `--spacing, -s`: Spacing between images in mm (default: 5.0, or value from config)
- `--image-override, -i`: Image name to use for all songs if it exists, otherwise use the one specified in gig YAML
- `--all-songs, -a`: Generate `_all.pdf` containing all songs from config (uses default image unless image-override is set)
- `--watch, -w`: Watch for changes and regenerate automatically

When using watch mode, the tool will monitor both the config file and all gig files in the gigs folder. Any changes to these files will automatically trigger PDF regeneration.

#### generate-schema

- `--config, -c`: Path to config YAML file (default: "config.yaml")
- `--output, -o`: Output JSON Schema file path (default: "gig-schema.json")
- `--watch, -w`: Watch config file for changes and regenerate schema automatically

### VS Code Autocomplete Support

Generate a JSON Schema for intelligent autocomplete when editing gig YAML files:

```bash
./gigsheets generate-schema --config config.yaml --output gig-schema.json
```

This creates a schema file that enables VS Code to provide:
- Autocomplete for song nicknames
- Autocomplete for image variants (e.g., `song#variant`)

#### Watch Mode

For development, you can use watch mode to automatically regenerate the schema when your config file changes:

```bash
./gigsheets generate-schema --config config.yaml --output gig-schema.json --watch
```

The command will continue running and regenerate the schema whenever it detects changes to the config file.

#### VS Code Setup

To use the schema in VS Code, add to your settings.json:
```json
{
  "yaml.schemas": {
    "./gig-schema.json": "*.yaml"
  }
}
```

See [SCHEMA_USAGE.md](SCHEMA_USAGE.md) for detailed setup instructions.

### Configuration File Format

The config file maps song nicknames to image paths. Supports both single images and multiple image variants:

```yaml
imageFolder: images
gigsFolder: gigs
outputFolder: pdf
spacing: 7.5  # Optional: spacing between images in mm (default: 5.0)
setlist:  # Optional: floor setlist settings
  highlightPadding: 0.5  # Yellow highlight padding in mm (0 disables padding)
  minFontSize: 32  # Song-title size in pt before preferring wrapping (greater than 0, up to 48)
songs:
  - nickname: song1
    title: A Song for the Stage  # Optional: display title used on floor setlists
    setlistNotes: ["Use OD pedal"]  # Optional: notes included on every floor setlist
    image: images/song1.png  # Single image (backward compatibility)
  - nickname: song2
    images:  # Multiple named images
      default: images/song2.png
      v2: images/song2-v2.png
      simplified: images/song2-simple.png
```

#### Spacing Configuration

You can configure the spacing between images in the PDF in three ways (in order of priority):

1. **Command-line flag**: `--spacing 10.0` (highest priority)
2. **Config file**: `spacing: 7.5` in your config.yaml
3. **Default value**: 5.0 mm (if not specified)

The command-line flag overrides the config file value, which in turn overrides the default.

### Gig File Format

The gig file defines sets of songs and includes the gig name:

```yaml
name: Sample Gig
sets:
  - name: set1
    songs:
      - song1
      - song2#v2  # Use specific image variant
      - song: song3
        annotations:
          - "V:Ruth"
      - group:
          songs:
            - song3
            - song: song4#v2
              annotations:
                - "V:Ruth"
          marginColour: "#4A90E2"  # Optional left-margin colour band for this group
  - name: set2
    generateSetlist: false  # Optional: omit the floor setlist for this set
    songs:
      - song5
      - song6
```

`songs` entries can be either:
- A string song reference (e.g., `song1` or `song2#v2`)
- An object with `song: <reference>` and optional `annotations: [<note>, ...]`
- An object with `group.songs: [<reference>, ...]` and optional `group.marginColour: "#RRGGBB"`

Groups are rendered with horizontal separator lines at group boundaries to provide clear visual separation while staying space-efficient. If `marginColour` is provided, a small coloured band is drawn in the left margin alongside each song in that group.

Annotations are printed sideways in the left margin beside the song; multiple annotations appear on the same line, separated by `/`. Use a song object when a song needs one or more annotations; grouped songs support the same string-or-object format:

```yaml
songs:
  - song: song1
    annotations:
      - "V:Ruth"
  - group:
      songs:
        - song: song2
          annotations: ["V:Stuart", "Capo 2"]
        - song3
```

#### Floor Setlists

By default, each set also gets a single-page, image-free setlist appended at the end of the gig PDF, suitable for placing on the floor onstage. Each page shows the set name and songs in performance order, including songs within groups. Songs use their optional `title` from config.yaml, falling back to the nickname without the image variant suffix when the title is absent or blank. Gig files still reference songs by nickname. Annotations appear horizontally beside their song title, separated by `/`, and wrap within the annotation column when needed.

Add optional `setlistNotes: ["Use OD pedal", "Boost solo"]` to a song in config.yaml for reminders that should always appear on floor setlists. These notes are combined with that song's gig-specific `annotations`, with config notes first, separated by `/`, and highlighted yellow behind the text with a little padding, including each wrapped line. This also applies to grouped songs and image variants. Config notes and yellow highlighting appear only on floor setlists; image song sheets still show only the gig-specific annotations.

Omitting `setlist` entirely (or using `setlist: {}`) uses both defaults: `highlightPadding: 0.5` and `minFontSize: 32`. Each property defaults independently, so setting only one leaves the other at its default.

The `setlist.highlightPadding` option in config.yaml controls the padding on all sides of each highlight, in millimetres (default: `0.5`; use `0` for no padding). It must be a finite, non-negative number and does not change text wrapping or spacing.

All song titles within a setlist use the same bold font size, with smaller annotations. The layout starts at 48 pt and reduces all titles together, down to `setlist.minFontSize` from config.yaml (default: `32` pt), to keep titles and annotations on one line. This setting must be greater than 0 and at most 48. If they cannot fit at that size, it starts again at 48 pt and allows wrapping rather than shrinking further just to fit the width. Text sizes then shrink together if needed to fit the entire set vertically on one page; this can go below the configured minimum for particularly long sets. Set `generateSetlist: false` on an individual set to omit its setlist; omit the property or set it to `true` to include it. Song sheets are generated regardless of this setting. The `--all-songs` reference PDF does not include a floor setlist.

#### Using Image Variants

Songs can reference specific image variants using the `#` syntax:
- `song2` - Uses the default image for song2
- `song2#v2` - Uses the "v2" variant of song2
- `song2#simplified` - Uses the "simplified" variant of song2

#### Image Override

You can override the image variant for all songs in a gig using the `--image-override` flag:

```bash
# Use the "v2" variant for all songs that have it
./gigsheets generate --config config.yaml --image-override v2
```

When an image override is specified:
- If a song has the specified variant (e.g., "v2"), that variant will be used
- If a song doesn't have the specified variant, it falls back to the variant specified in the gig YAML
- This is useful for generating different versions of the same gig (e.g., simplified versions, transposed versions, etc.)

#### All Songs PDF

Generate a PDF containing all songs from your config file using the `--all-songs` flag:

```bash
# Generate _all.pdf with all songs (using default images)
./gigsheets generate --config config.yaml --all-songs

# Generate _all_v2.pdf with a specific variant where available
./gigsheets generate --config config.yaml --all-songs --image-override v2

# Generate _all_simplified.pdf with the simplified variant
./gigsheets generate --config config.yaml --all-songs --image-override simplified
```

When `--all-songs` is specified:
- In addition to generating PDFs for each gig file, an `_all.pdf` file is created
- If `--image-override` is also specified, the filename becomes `_all_<variant>.pdf` (e.g., `_all_v2.pdf`)
- The PDF contains all songs defined in the config file
- By default, it uses the "default" image for each song
- If `--image-override` is specified, it uses that variant where available
- Songs are presented in the order they appear in the config file
- This is useful for creating a complete reference sheet of all available songs

## Example

See the `example/` directory for sample configuration and gig files.

To generate PDFs from the example files:

```bash
./gigsheets generate --config example/config.yaml
```

Or use watch mode during development:

```bash
./gigsheets generate --config example/config.yaml --watch
```

## Features

- **Smart image cropping**: Automatically removes white/transparent space from the top, left, and bottom edges of images (in-memory processing)
- Combines song images efficiently on pages to save space
- Automatically starts new pages when switching sets or when space is insufficient
- Adds footers with gig name and page numbers
- Only scales images when they exceed page width (preserves natural dimensions)
- Supports PNG, JPEG, and other common image formats
- Provides clear error messages for missing files or songs
- Organizes songs by sets without separate title pages
- No temporary files created - all processing done in memory

## Release Process

This project uses [GoReleaser](https://goreleaser.com/) for automated builds and releases:

- **Automatic releases**: Every push to the `main` branch triggers a release with version `v0.1.<build_number>` (e.g., `v0.1.42`)
- **Cross-platform builds**: Automatically builds binaries for Linux, macOS, and Windows (both amd64 and arm64)
- **GitHub Releases**: Releases are automatically published to GitHub with checksums and changelog

### Creating a Release

Simply push to main to trigger an automatic release:
```bash
git push origin main
```

Each push will create a new release with an incrementing build number.

## Dependencies

- [Cobra](https://github.com/spf13/cobra) - CLI framework
- [YAML v3](https://gopkg.in/yaml.v3) - YAML parsing
- [gofpdf](https://github.com/jung-kurt/gofpdf) - PDF generation