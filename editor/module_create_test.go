package editor

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onix-engine/onix/project/compiler"
)

func TestModuleSystemCreateRootEntryAndReload(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "demo")
	compiled, err := CreateModuleProject(directory, CreateProjectOptions{Width: 750, Height: 1624})
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Spec.Entry != "main.json" || compiled.Spec.Window.Title != "demo" || len(compiled.Scenes) != 1 || len(compiled.Scenes[0].Instances) != 0 {
		t.Fatalf("unexpected scaffold: %+v", compiled)
	}
	for _, file := range []string{"main.go", "onix_generated.go", "resources/scenes/main.json", "resources/project.json"} {
		if _, err := os.Stat(filepath.Join(directory, filepath.FromSlash(file))); err != nil {
			t.Fatal(err)
		}
	}
	for _, old := range []string{"resources/scenes.json", "resources/resources.json", "resources/scenes/main.scene.json"} {
		if _, err := os.Stat(filepath.Join(directory, filepath.FromSlash(old))); !os.IsNotExist(err) {
			t.Fatalf("unexpected old entry %s: %v", old, err)
		}
	}
	if _, err := parser.ParseFile(token.NewFileSet(), filepath.Join(directory, "main.go"), nil, parser.AllErrors); err != nil {
		t.Fatal(err)
	}
	loaded, err := compiler.CompileProject(os.DirFS(directory), ".")
	if err != nil || loaded.Spec.Entry != compiled.Spec.Entry {
		t.Fatalf("reload scaffold: %v", err)
	}
	// This guard protects main.go when the user has edited their bootstrap.
	main := filepath.Join(directory, "main.go")
	userSource := []byte("package main\n\nfunc main() {}\n")
	if err := os.WriteFile(main, userSource, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateModuleProject(directory, CreateProjectOptions{Width: 100, Height: 100}); err == nil {
		t.Fatal("existing project was overwritten")
	}
	data, err := os.ReadFile(main)
	if err != nil || string(data) != string(userSource) {
		t.Fatal("user main.go was overwritten")
	}
}

func TestModuleSystemCreateDoesNotPartiallyOverwriteEntries(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "main.go"), []byte("owned"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := CreateModuleProject(directory, CreateProjectOptions{Width: 750, Height: 1624})
	if err == nil || !strings.Contains(err.Error(), "main.go") {
		t.Fatalf("expected existing main.go diagnostic, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(directory, "resources", "project.json")); !os.IsNotExist(err) {
		t.Fatal("project.json was written before the entry conflict was found")
	}
	if _, err := CreateModuleProject(filepath.Join(directory, "invalid"), CreateProjectOptions{}); err == nil {
		t.Fatal("invalid dimensions accepted")
	}
}

func TestModuleSystemGeneratedMainCompiles(t *testing.T) {
	directory := t.TempDir()
	if _, err := CreateModuleProject(directory, CreateProjectOptions{Width: 750, Height: 1624}); err != nil {
		t.Fatal(err)
	}
	// Compile the generated entry without executing main or opening a window.
	command := exec.Command("go", "test", "-mod=mod", ".")
	command.Dir = directory
	command.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated main.go does not compile: %v\n%s", err, output)
	}
}

func TestCreateModuleProjectUsesCanonicalRegistry(t *testing.T) {
	dir := t.TempDir()
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 640, Height: 480}); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "onix_generated.go")
	before, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(name)
	if err != nil || string(before) != string(after) {
		t.Fatal("new project registry diverged from normal generation", err)
	}
}

func TestCreateModuleProjectRollsBackGenerationFailure(t *testing.T) {
	dir := t.TempDir()
	moduleBuildFile(t, dir, "bad/mod.json", `{"bad":true}`)
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 640, Height: 480}); err == nil {
		t.Fatal("accepted broken module")
	}
	for _, name := range []string{"main.go", "go.mod", "go.sum", "resources/project.json", "resources/scenes/main.json", "onix_generated.go"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("left scaffold file", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "bad/mod.json")); err != nil {
		t.Fatal(err)
	}
}
