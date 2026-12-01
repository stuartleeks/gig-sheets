package cmd

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/cobra"
)

var (
	schemaConfigFile string
	schemaOutputFile string
	schemaWatch      bool
)

var generateSchemaCmd = &cobra.Command{
	Use:   "generate-schema",
	Short: "Generate JSON Schema for gig YAML files from config",
	Long: `Generate a JSON Schema file that provides VS Code autocomplete for gig YAML files.
The schema includes completion for song nicknames and image variants based on the config file.`,
	Run: runGenerateSchema,
}

func init() {
	generateSchemaCmd.Flags().StringVarP(&schemaConfigFile, "config", "c", "config.yaml", "Path to config YAML file")
	generateSchemaCmd.Flags().StringVarP(&schemaOutputFile, "output", "o", "gig-schema.json", "Output JSON Schema file path")
	generateSchemaCmd.Flags().BoolVarP(&schemaWatch, "watch", "w", false, "Watch config file for changes and regenerate schema automatically")
}

func runGenerateSchema(cmd *cobra.Command, args []string) {
	// Generate schema once
	if err := generateAndWriteSchema(); err != nil {
		log.Fatalf("Error generating schema: %v", err)
	}

	// If watch mode is enabled, watch for changes
	if schemaWatch {
		watchConfigFile()
	}
}

func generateAndWriteSchema() error {
	// Load configuration to extract song nicknames and image variants
	config, err := loadConfig(schemaConfigFile)
	if err != nil {
		return fmt.Errorf("error loading config file: %w", err)
	}

	// Generate the JSON Schema
	schema, err := generateJSONSchema(config)
	if err != nil {
		return fmt.Errorf("error generating schema: %w", err)
	}

	// Write schema to file
	err = writeSchemaFile(schema, schemaOutputFile)
	if err != nil {
		return fmt.Errorf("error writing schema file: %w", err)
	}

	fmt.Printf("Successfully generated JSON Schema: %s\n", schemaOutputFile)

	if !schemaWatch {
		// Only show VS Code instructions once in non-watch mode
		fmt.Println("To use in VS Code, add this to your settings.json:")

		absPath, err := filepath.Abs(schemaOutputFile)
		if err != nil {
			absPath = schemaOutputFile
		}
		fmt.Printf(`"yaml.schemas": {
  "%s": "*.yaml"
}`, absPath)
		fmt.Println()
	}

	return nil
}

func watchConfigFile() {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Fatalf("Error creating file watcher: %v", err)
	}
	defer func() {
		if err := watcher.Close(); err != nil {
			log.Printf("Error closing watcher: %v", err)
		}
	}()

	// Get absolute path of config file for watching
	absConfigPath, err := filepath.Abs(schemaConfigFile)
	if err != nil {
		log.Fatalf("Error resolving config file path: %v", err)
	}

	// Watch the directory containing the config file
	// This helps handle cases where editors replace files (create temp + rename)
	configDir := filepath.Dir(absConfigPath)
	configFileName := filepath.Base(absConfigPath)

	err = watcher.Add(configDir)
	if err != nil {
		log.Fatalf("Error watching config directory: %v", err)
	}

	fmt.Printf("Watching %s for changes... (press Ctrl+C to stop)\n", absConfigPath)

	// Watch for events
	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}

			// Only process events for our config file
			if filepath.Base(event.Name) != configFileName {
				continue
			}

			// React to write or create events
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) {
				fmt.Printf("\nDetected change in %s, regenerating schema...\n", event.Name)
				if err := generateAndWriteSchema(); err != nil {
					log.Printf("Error regenerating schema: %v", err)
				}
			}

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Printf("Watcher error: %v", err)
		}
	}
}

// JSONSchema represents the structure of a JSON Schema
type JSONSchema struct {
	Schema      string                 `json:"$schema"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Type        string                 `json:"type"`
	Properties  map[string]interface{} `json:"properties"`
	Required    []string               `json:"required,omitempty"`
}

func generateJSONSchema(config *Config) (*JSONSchema, error) {
	// Extract song completions including image variants
	songCompletions := make([]string, 0)

	for _, song := range config.Songs {
		songCompletions = append(songCompletions, song.Nickname)

		// Add image variants for songs with multiple images
		if len(song.Images) > 1 {
			for variant := range song.Images {
				if variant != "default" {
					songCompletions = append(songCompletions, fmt.Sprintf("%s#%s", song.Nickname, variant))
				}
			}
		}
	}

	annotationSchema := map[string]interface{}{
		"type":        "array",
		"description": "Optional notes displayed in the left margin beside the song",
		"items":       map[string]interface{}{"type": "string"},
	}
	songReferenceSchema := map[string]interface{}{
		"oneOf": []interface{}{
			map[string]interface{}{
				"type":        "string",
				"description": "Song nickname, optionally with image variant (e.g., 'song1' or 'song1#v2')",
				"enum":        songCompletions,
				"examples":    songCompletions[:min(10, len(songCompletions))],
			},
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"song": map[string]interface{}{
						"type":        "string",
						"description": "Single song nickname, optionally with image variant",
						"enum":        songCompletions,
						"examples":    songCompletions[:min(10, len(songCompletions))],
					},
					"annotations": annotationSchema,
				},
				"required":             []string{"song"},
				"additionalProperties": false,
			},
		},
	}

	// Create the schema
	songItemSchema := map[string]interface{}{
		"description": "Song item as a string, a single-song object, or a grouped-song object",
		"oneOf": []interface{}{
			map[string]interface{}{
				"type":        "string",
				"description": "Song nickname, optionally with image variant (e.g., 'song1' or 'song1#v2')",
				"enum":        songCompletions,
				"examples":    songCompletions[:min(10, len(songCompletions))], // Limit examples to first 10
			},
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"song": map[string]interface{}{
						"type":        "string",
						"description": "Single song nickname, optionally with image variant",
						"enum":        songCompletions,
						"examples":    songCompletions[:min(10, len(songCompletions))],
					},
					"annotations": annotationSchema,
				},
				"required":             []string{"song"},
				"additionalProperties": false,
			},
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"group": map[string]interface{}{
						"type":        "object",
						"description": "Grouped songs rendered with separator lines around group boundaries",
						"properties": map[string]interface{}{
							"songs": map[string]interface{}{
								"type":        "array",
								"description": "List of songs in this group",
								"items":       songReferenceSchema,
								"minItems":    1,
							},
							"marginColour": map[string]interface{}{
								"type":        "string",
								"description": "Optional left-margin group marker color in #RRGGBB format",
								"pattern":     "^#?[0-9A-Fa-f]{6}$",
							},
						},
						"required":             []string{"songs"},
						"additionalProperties": false,
					},
				},
				"required":             []string{"group"},
				"additionalProperties": false,
			},
		},
	}

	schema := &JSONSchema{
		Schema:      "http://json-schema.org/draft-07/schema#",
		Title:       "Gig Configuration Schema",
		Description: "Schema for gigsheets gig YAML files with autocomplete for songs and image variants",
		Type:        "object",
		Properties: map[string]interface{}{
			"name": map[string]interface{}{
				"type":        "string",
				"description": "Name of the gig",
			},
			"sets": map[string]interface{}{
				"type":        "array",
				"description": "List of sets in the gig",
				"items": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"name": map[string]interface{}{
							"type":        "string",
							"description": "Name of the set",
						},
						"generateSetlist": map[string]interface{}{
							"type":        "boolean",
							"description": "Append a single-page floor setlist with song names and annotations for this set",
							"default":     true,
						},
						"songs": map[string]interface{}{
							"type":        "array",
							"description": "List of set items containing songs and optional groups",
							"items":       songItemSchema,
						},
					},
					"required": []string{"name", "songs"},
				},
			},
		},
		Required: []string{"name", "sets"},
	}

	return schema, nil
}

func writeSchemaFile(schema *JSONSchema, filename string) error {
	// Create output directory if it doesn't exist
	dir := filepath.Dir(filename)
	if dir != "." {
		err := os.MkdirAll(dir, 0755)
		if err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	// Marshal schema to JSON with pretty formatting
	data, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal schema to JSON: %w", err)
	}

	// Write to file
	err = os.WriteFile(filename, data, 0644)
	if err != nil {
		return fmt.Errorf("failed to write schema file: %w", err)
	}

	return nil
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
