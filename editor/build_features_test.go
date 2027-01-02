package editor

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"
)

// Run the reduced implementations with the actual build overlay. Keep these
// tests out of regular package builds, where the full implementations apply.
func TestReducedFeatureOverlay(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	layout := projectBuildLayout{BaseDir: stage, AppDir: filepath.Join(stage, "app"), omitted: buildOmissions{
		html:                     htmlFloat | htmlMotion | htmlOverflow | htmlSelect | htmlTextEditing,
		omitMarkdownHighlighting: true,
		omitUltraHDR:             true,
		omitUILayout:             true,
		omitUIScroll:             true,
	}}
	files := map[string]string{}
	for _, name := range []string{
		"html/layout/float_disabled_test.go",
		"html/style/motion_disabled_test.go",
		"ui/markdown/highlight_disabled_test.go",
		"ui_disabled_test.go",
	} {
		name = filepath.Join(root, filepath.FromSlash(name))
		files[name] = filepath.Join(filepath.Dir(name), "testdata", filepath.Base(name))
	}
	if err := layout.writeBuildOverlay(root, BuildModeRelease, files); err != nil {
		t.Fatal(err)
	}
	const reducedTests = "^(TestFlexWithoutFloatsNeedsNoBoxScratch|TestCascadeWithoutMotion|TestPlainMarkdownKeepsKnownLanguageCode|TestHTMLWithoutNativeLayoutOrScroll)$"
	cmd := exec.Command("go", "test", "-p", "2", "-overlay", layout.OverlayPath, "-tags", "onix_release",
		"-run", reducedTests, "-v", "./html/layout", "./html/style", "./ui/markdown", ".")
	cmd.Dir = root
	log, err := cmd.CombinedOutput()
	if err != nil || bytes.Count(log, []byte("--- PASS: Test")) != 4 {
		t.Fatalf("reduced feature tests: %v\n%s", err, log)
	}
	cmd = exec.Command("go", "list", "-deps", "-overlay", layout.OverlayPath, "-tags", "onix_release", "./ui/markdown")
	cmd.Dir = root
	deps, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("resolve reduced imports: %v\n%s", err, deps)
	}
	for _, pkg := range []string{"syntax", "internal/textmate", "project/compiler", "graphics/codec/ultrahdr"} {
		if bytes.Contains(deps, []byte(engineModule+"/"+pkg+"\n")) {
			t.Errorf("unexpected dependency %s", pkg)
		}
	}
}
