package editor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/window"
)

// CreateProjectOptions configures the authoring scaffold. Module folders and
// their private resource layouts are created by the module author.
type CreateProjectOptions struct {
	Title string
	// Used when there is no enclosing go.mod. EngineDirectory selects a local
	// engine checkout; EngineVersion selects a published module version.
	ModulePath      string
	EngineDirectory string
	EngineVersion   string
	Width           int
	Height          int
}

// CreateModuleProject creates the module-system project entry.
// Existing entry files are never overwritten, including user main.go.
// It returns the same compiled representation used by the authoring validator.
func CreateModuleProject(directory string, options CreateProjectOptions) (*project.CompiledProject, error) {
	if strings.TrimSpace(directory) == "" {
		return nil, fmt.Errorf("project directory is required")
	}
	if options.Width <= 0 || options.Height <= 0 {
		return nil, fmt.Errorf("project width and height must be positive")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	if options.Title == "" {
		options.Title = filepath.Base(absolute)
	}
	spec := project.ProjectSpec{
		Entry:      project.SceneID(project.DefaultSceneFile),
		Scenes:     []project.SceneID{project.SceneID(project.DefaultSceneFile)},
		ClearColor: "#14161b",
		Window:     project.WindowConfig{Width: options.Width, Height: options.Height, Title: options.Title},
		Viewport:   project.SizeConfig{Width: options.Width, Height: options.Height, Mode: window.ViewportModeContain},
	}
	if err := compiler.ValidateProjectSpec(spec); err != nil {
		return nil, err
	}
	manifest, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return nil, err
	}
	type entry struct {
		name string
		data []byte
	}
	files := []entry{
		{"resources/project.json", append(manifest, '\n')},
		{project.ScenePath(project.SceneID(project.DefaultSceneFile)), []byte("{\n  \"modules\": []\n}\n")},
		{"main.go", []byte(moduleProjectMain)},
		// Reserve generator destinations before writing any user files.
		{"onix_generated.go", nil},
		{"contracts/onix_generated.go", nil},
	}
	hasModule := false
	for current := absolute; ; current = filepath.Dir(current) {
		if _, err := os.Stat(filepath.Join(current, "go.mod")); err == nil {
			hasModule = true
			break
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	if !hasModule {
		if options.EngineDirectory == "" && options.EngineVersion == "" {
			_, file, _, ok := runtime.Caller(0)
			if ok {
				root, err := findRepoRoot(filepath.Dir(file))
				if name, _ := modulePath(root); err == nil && name == "github.com/onix-engine/onix" {
					options.EngineDirectory = root
				}
			}
			if options.EngineDirectory == "" {
				return nil, fmt.Errorf("cannot locate local engine; specify an engine directory or version")
			}
		}
		name := options.ModulePath
		if name == "" {
			name = "game.local/" + strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
					return r
				}
				return '-'
			}, filepath.Base(absolute))
		}
		if strings.ContainsAny(name, " \t\r\n\\\"") || strings.Contains(name, "..") {
			return nil, fmt.Errorf("invalid Go module path %q", name)
		}
		version := options.EngineVersion
		if version == "" {
			version = "v0.0.0"
		}
		if strings.ContainsAny(version, " \t\r\n\"") {
			return nil, fmt.Errorf("invalid engine version %q", version)
		}
		text := fmt.Sprintf("module %s\n\ngo 1.27.0\n\nrequire github.com/onix-engine/onix %s\n", name, version)
		if options.EngineDirectory != "" {
			engine, err := filepath.Abs(options.EngineDirectory)
			if err != nil {
				return nil, err
			}
			if _, err := os.Stat(filepath.Join(engine, "go.mod")); err != nil {
				return nil, fmt.Errorf("local engine: %w", err)
			}
			text += fmt.Sprintf("\nreplace github.com/onix-engine/onix => %q\n", filepath.ToSlash(engine))
			if sums, err := os.ReadFile(filepath.Join(engine, "go.sum")); err == nil {
				files = append(files, entry{"go.sum", sums})
			} else if !os.IsNotExist(err) {
				return nil, err
			}
		}
		files = append(files, entry{"go.mod", []byte(text)})
	}
	// Preflight every destination before writing any project file. Lstat also
	// prevents replacing a dangling link at a reserved entry path.
	for _, file := range files {
		name := filepath.Join(absolute, filepath.FromSlash(file.name))
		if _, err := os.Lstat(name); err == nil {
			return nil, fmt.Errorf("project entry already exists: %s", name)
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Join(absolute, filepath.FromSlash(project.SceneDirectory)), 0o755); err != nil {
		return nil, err
	}
	created := make([]string, 0, len(files))
	rollback := func() {
		for _, name := range created {
			_ = os.Remove(name)
		}
	}
	for _, file := range files {
		name := filepath.Join(absolute, filepath.FromSlash(file.name))
		if file.data == nil {
			continue
		}
		output, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			rollback()
			return nil, err
		}
		created = append(created, name)
		_, writeErr := output.Write(file.data)
		closeErr := output.Close()
		if writeErr != nil {
			rollback()
			return nil, writeErr
		}
		if closeErr != nil {
			rollback()
			return nil, closeErr
		}
	}
	inputs, err := GenerateModuleProject(absolute)
	if err != nil {
		rollback()
		return nil, err
	}
	return inputs.CompiledProject, nil
}

// Generated behavior registration lives in a separate file; subsequent
// authoring operations do not rewrite this user-owned entry.
const moduleProjectMain = `package main

import (
	"github.com/onix-engine/onix"
)

func main() {
	compiled, source, err := onix.OpenModuleProject()
	if err != nil {
		panic(err)
	}
	app := onix.NewApp()
	registry, err := OnixRegistry()
	if err != nil { panic(err) }
	if err := OnixInstallSystems(app); err != nil { panic(err) }
	if err := OnixOpenWindow(app, compiled.Spec, source); err != nil { panic(err) }
	if _, err := app.LoadModules[OnixContentProfile](compiled, registry, OnixModuleOptions(source)); err != nil {
		panic(err)
	}
	if err := app.Run(); err != nil {
		panic(err)
	}
}
`
