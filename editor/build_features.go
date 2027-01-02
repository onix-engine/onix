package editor

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/onix-engine/onix/project"
)

const engineModule = "github.com/onix-engine/onix"

// These implementations also remove imports with package initialization
// (in particular image/jpeg's format registration).
//
//go:embed templates/features/environment_ultrahdr.go.tmpl
var noUltraHDR string

//go:embed templates/features/highlight.go.tmpl
var plainMarkdown string

// Generate only packages that differ from the direct-build defaults. The
// constants must be visible in their consumers, including array lengths in scene.
func (o buildOmissions) featureSources() map[string]string {
	files := make(map[string]string)
	if o.packedLaunchLogo != "" {
		files["launch_logo.go"] = fmt.Sprintf("package onix\n\nconst packedLaunchLogo = %q\n", o.packedLaunchLogo)
	}
	if o.html != 0 {
		var source strings.Builder
		source.WriteString("package htmlfeatures\n\nconst (\n")
		for _, feature := range [...]struct {
			name string
			bit  htmlFeatures
		}{
			{"TextEditing", htmlTextEditing}, {"Grid", htmlGrid}, {"Table", htmlTable},
			{"Motion", htmlMotion}, {"Select", htmlSelect}, {"Gradient", htmlGradient},
			{"BoxShadow", htmlBoxShadow}, {"Filter", htmlFilter}, {"ImageSize", htmlImageSize},
			{"Images", htmlImageSize}, {"Float", htmlFloat}, {"Composite", htmlComposite},
			{"Forms", htmlForms}, {"Overflow", htmlOverflow}, {"Transform", htmlTransform},
			{"BackgroundLayers", htmlBackgroundLayers}, {"Calc", htmlCalc}, {"WideKeywords", htmlWideKeywords},
		} {
			fmt.Fprintf(&source, "\t%s = %t\n", feature.name, o.html&feature.bit == 0)
		}
		compiled := o.html&htmlSourceParser != 0
		fmt.Fprintf(&source, "\tCompiled = %t\n\tStaticCSS = %t\n\tOmitSource = %t\n)\n", compiled, compiled && o.html&htmlRuntimeCSS != 0, compiled && o.omitHTMLSource)
		files["internal/htmlfeatures/features.go"] = source.String()
	}
	if o.namedResources != 0 {
		files["project/mod_resources.go"] = fmt.Sprintf("package project\n\nconst moduleResources NamedResourceKinds = %d\n", project.AllNamedResources&^o.namedResources)
	}
	if o.omitUltraHDR {
		files["project/environment_ultrahdr.go"] = noUltraHDR
	}
	if o.omitMarkdownHighlighting {
		files["ui/markdown/highlight.go"] = plainMarkdown
	}
	if o.defaultSpriteLayers {
		files["app_sprite_layers.go"] = "package onix\n\nconst defaultSpriteLayers2D = false\n"
	}
	if o.omitUILayout || o.omitUIScroll {
		files["internal/uifeatures/features.go"] = fmt.Sprintf("package uifeatures\n\nconst (\n\tNativeLayout = %t\n\tScroll = %t\n)\n", !o.omitUILayout, !o.omitUIScroll)
	}
	if o.omitPNGGlyphs || o.omitCFFGlyphs {
		files["font/features.go"] = fmt.Sprintf("package font\n\nconst (\n\tpngGlyphsEnabled = %t\n\tcffGlyphsEnabled = %t\n)\n", !o.omitPNGGlyphs, !o.omitCFFGlyphs)
	}
	if o.renderOutputs || o.paintLists || o.omitTextLayout || o.omitEffectSnapshots {
		files["scene/render_features.go"] = fmt.Sprintf(`package scene

const (
	effectSnapshots2D = %t
	textLayoutEnabled = %t
	renderOutputInputCount2D = %d
	paintListInputCount2D = %d
)
`, !o.omitEffectSnapshots, !o.omitTextLayout, retainedInputCount(o.renderOutputs), retainedInputCount(o.paintLists))
	}
	return files
}

func retainedInputCount(omit bool) int {
	if omit {
		return 0
	}
	return 1
}

func (layout projectBuildLayout) addFeatureOverlay(root string, replacements map[string]string) error {
	files := layout.omitted.featureSources()
	if len(files) == 0 {
		return nil
	}
	dir := filepath.Join(layout.AppDir, ".features")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	engine, err := featureEngineDir(root, dir, replacements)
	if err != nil {
		return err
	}
	for name, source := range files {
		virtual := filepath.Join(engine, filepath.FromSlash(name))
		if _, err := os.Stat(virtual); err != nil {
			return fmt.Errorf("locate engine feature file: %w", err)
		}
		file := filepath.Join(dir, strings.ReplaceAll(name, "/", "_"))
		if err := os.WriteFile(file, []byte(moduleGeneratedHeader+source), 0o644); err != nil {
			return err
		}
		replacements[virtual] = file
	}
	return nil
}

// Resolve the engine used by the game, which can differ from the editor's
// checkout. Go prohibits overlays below GOMODCACHE. Give a downloaded engine
// a build-local path and redirect the dependency only in the overlay.
func featureEngineDir(root, dir string, replacements map[string]string) (string, error) {
	if name, err := modulePath(root); err != nil || name == engineModule {
		return root, err
	}
	goPath := func(args ...string) (string, error) {
		cmd := exec.Command("go", args...)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				return "", fmt.Errorf("locate Onix module: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
			}
			return "", fmt.Errorf("locate Onix module: %w", err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	engine, err := goPath("list", "-find", "-f", "{{.Dir}}", engineModule)
	if err != nil {
		return "", err
	}
	cache, err := goPath("env", "GOMODCACHE")
	if err != nil {
		return "", err
	}
	if relative, err := filepath.Rel(cache, engine); err != nil || !pathWithinRoot(relative) {
		return engine, nil
	}
	staged := filepath.Join(dir, "engine")
	if err := os.Symlink(engine, staged); err != nil {
		if err := os.CopyFS(staged, os.DirFS(engine)); err != nil {
			return "", err
		}
	}
	mod := filepath.Join(root, "go.mod")
	data, err := os.ReadFile(mod)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "build.mod")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return "", err
	}
	cmd := exec.Command("go", "mod", "edit", "-replace="+engineModule+"="+filepath.ToSlash(staged), file)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("stage cached Onix module: %w: %s", err, output)
	}
	replacements[mod] = file
	return staged, nil
}
