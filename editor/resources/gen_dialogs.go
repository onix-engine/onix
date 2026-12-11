//go:build ignore

package main

import (
	"bytes"
	"compress/flate"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	files, err := filepath.Glob("dialog/*.html")
	if err != nil || len(files) == 0 {
		log.Fatalf("find dialog templates: %v (%d files)", err, len(files))
	}
	templates := make(map[string]string, len(files))
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			log.Fatal(err)
		}
		templates[strings.TrimSuffix(filepath.Base(file), ".html")] = string(source)
	}
	var packed bytes.Buffer
	writer, err := flate.NewWriter(&packed, flate.BestCompression)
	if err != nil {
		log.Fatal(err)
	}
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(templates); err != nil {
		log.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("dialog/templates.deflate", packed.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}
