package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleSystemNewAndCheckCommands(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "demo")
	var output bytes.Buffer
	if err := run([]string{"new", "-width", "800", "-height", "600", directory}, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Entry: main.json") {
		t.Fatalf("unexpected output: %s", output.String())
	}
	output.Reset()
	if err := run([]string{"check", directory}, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "1 scenes, 0 module definitions") {
		t.Fatalf("unexpected check output: %s", output.String())
	}
	if err := os.WriteFile(filepath.Join(directory, "resources", "scenes", "main.json"), []byte(`{"modules":[{"id":"x","mod":"missing"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"check", directory}, &output); err == nil || !strings.Contains(err.Error(), "main.json: modules[0].mod") {
		t.Fatalf("check did not return the source diagnostic: %v", err)
	}
}

func TestModuleSystemCommandArguments(t *testing.T) {
	for _, args := range [][]string{{"new"}, {"new", "-width", "0", t.TempDir()}, {"check"}, {"check", "a", "b"}} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Fatalf("invalid arguments accepted: %v", args)
		}
	}
}

func TestBuildResourcesOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	var output bytes.Buffer
	if err := run([]string{"new", dir}, &output); err != nil {
		t.Fatal(err)
	}
	// A resource export must work without the project's Go sources or toolchain.
	if err := os.Remove(filepath.Join(dir, "main.go")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	for attempt := range 2 {
		output.Reset()
		if err := run([]string{"build", "-resources-only", "-platform", "web", "-backend", "webgl", "-mode", "release", dir}, &output); err != nil {
			t.Fatal(err)
		}
		export := filepath.Join(dir, "dist", "resources", "web-release")
		if !strings.Contains(output.String(), "Built "+export) {
			t.Fatal(output.String())
		}
		files, err := os.ReadDir(export)
		if err != nil || len(files) != 2 || files[0].Name() != "base.dat" || files[1].Name() != "catalog.bin" {
			t.Fatalf("export = %v, %v", files, err)
		}
		if attempt == 1 && !strings.Contains(output.String(), "Cached resource packages ready") {
			t.Fatal(output.String())
		}
	}
}
