package editor

import (
	"archive/zip"
	"debug/elf"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/render"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func TestWorkspaceHarmonyOSBuildDefaults(t *testing.T) {
	a := workspaceEditorFixture(t)
	t.Setenv("DEVECO_SDK_HOME", "")
	t.Setenv("ONIX_HARMONY_GOROOT", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cache, "onix", "harmonyos")
	tools, compiler := filepath.Join(root, "command-line-tools"), filepath.Join(root, "go-hmos")
	for _, path := range []string{filepath.Join(tools, "bin", "hvigorw"), filepath.Join(compiler, "bin", "go")} {
		path = hostExecutableName(path)
		writeBuildTestFile(t, path, "")
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	world := ecs.NewWorld()
	a.action("debug.build")
	syncWorkspaceTest(t, a, world)
	click := func(id string) { workspaceDialogTestEvent(t, a, world, id, "", htmlui.EventClick) }
	click("build-platform-harmonyos")
	for field, want := range map[string]string{buildHarmonyToolsField: tools, buildHarmonyGoField: compiler} {
		if value := a.dialogFields[htmlDialogFieldID("build", field)].Value; value != want {
			t.Fatalf("%s = %q, want %q", field, value, want)
		}
	}
	projectDir := filepath.Join(a.Document.ProjectDir, "dist", "harmonyos")
	check := func(label, output string) {
		t.Helper()
		button := titlebarButtonTag(t, world, a.dialogUI.htmlDialogs["build"], "build-submit")
		if !strings.Contains(button, ">"+label+"<") || a.buildOptions.outputDir() != output {
			t.Fatalf("unexpected build action %s for %s", button, a.buildOptions.outputDir())
		}
	}
	check("Build HAP", filepath.Join(projectDir, harmonyHAPDir))
	click("build-package-format-project")
	check("Export Project", projectDir)
	click("build-close")
	a.action("debug.build")
	syncWorkspaceTest(t, a, world)
	check("Export Project", projectDir)
}

func TestWorkspaceHarmonyOSBuildAndExport(t *testing.T) {
	if os.Getenv("ONIX_TEST_HARMONYOS_HAP") != "1" {
		t.Skip("set ONIX_TEST_HARMONYOS_HAP=1 to run the HarmonyOS packaging tools")
	}
	dir := filepath.Join(t.TempDir(), "demo")
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 640, Height: 480, ModulePath: "example.com/game"}); err != nil {
		t.Fatal(err)
	}
	a, err := NewModuleEditor(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.dispose)
	a.width, a.height = 1280, 720
	world := ecs.NewWorld()
	click := func(id string) { workspaceDialogTestEvent(t, a, world, id, "", htmlui.EventClick) }
	build := func() {
		t.Helper()
		click("build-submit")
		for a.buildDone != nil {
			time.Sleep(20 * time.Millisecond)
			a.updateModuleBuild()
		}
		syncWorkspaceTest(t, a, world)
		if a.activeWorkspaceDialog() != "build-success" {
			t.Fatal(a.status, a.buildError)
		}
	}
	a.action("debug.build")
	syncWorkspaceTest(t, a, world)
	click("build-platform-harmonyos")
	click("build-package-format-project")
	build()
	if a.buildDirectory != a.buildArtifact || !isRegularFile(filepath.Join(a.buildDirectory, harmonyLibrary)) {
		t.Fatalf("invalid DevEco project output %s", a.buildArtifact)
	}
	click("build-success-ok")
	a.action("debug.build")
	syncWorkspaceTest(t, a, world)
	click("build-package-format-hap")
	build()
	if filepath.Dir(a.buildArtifact) != a.buildDirectory || filepath.Ext(a.buildArtifact) != ".hap" {
		t.Fatalf("invalid HAP output %s in %s", a.buildArtifact, a.buildDirectory)
	}
	hap, err := zip.OpenReader(a.buildArtifact)
	if err != nil {
		t.Fatal(err)
	}
	defer hap.Close()
	if !slices.ContainsFunc(hap.File, func(file *zip.File) bool { return file.Name == "libs/arm64-v8a/libonix.so" }) {
		t.Fatal("HAP does not contain the native library")
	}
}

func TestHarmonyOSProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 640, Height: 480, ModulePath: "example.com/game"}); err != nil {
		t.Fatal(err)
	}
	// A mismatched build tag must fail the actual compilation.
	moduleBuildFile(t, dir, "other.go", "//go:build !harmonyos || !onix_webgl || !js || !wasm\n\npackage main\nvar _ = wrongBuildTarget\n")
	moduleBuildFile(t, dir, "host/harmonyos/entry/src/main/resources/base/element/custom.json", `{"string":[{"name":"custom","value":"__BUNDLE_NAME__"}]}`)
	t.Chdir(filepath.Dir(dir))
	options := DefaultBuildOptions(filepath.Base(dir))
	options.Platform, options.PackageFormat = BuildPlatformHarmonyOS, BuildPackageProject
	options.Backend = render.BackendWebGL
	options.AppName = `游戏 "Onix"`
	options.HarmonyBundleName = "com.example.game"
	options.HarmonyTools = filepath.Join(dir, "missing")
	output, err := BuildProject(options)
	if err != nil {
		t.Fatal(err)
	}
	if output != filepath.Join(dir, "dist", "harmonyos") {
		t.Fatalf("unexpected project directory %s", output)
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(output, path))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(path, ".json") || strings.HasSuffix(path, ".json5") {
			if !json.Valid(data) {
				t.Fatalf("invalid generated file %s: %s", path, data)
			}
		}
		return string(data)
	}
	if !strings.Contains(read("AppScope/app.json5"), `"bundleName": "com.example.game"`) ||
		!strings.Contains(read("AppScope/resources/base/element/string.json"), `游戏 \"Onix\"`) ||
		!strings.Contains(read("entry/src/main/resources/base/element/custom.json"), options.HarmonyBundleName) {
		t.Fatal("incorrect application metadata or host overlay")
	}
	loader := read(harmonyRawDir + "/index.html")
	if !strings.Contains(loader, "resources/main.wasm") || strings.Contains(loader, "main.wasm.br") || strings.Contains(loader, "webgpu.js") {
		t.Fatal("expected uncompressed WebGL loader")
	}
	for _, path := range []string{
		"AppScope/resources/base/media/app_icon.png", "entry/src/main/ets/pages/Index.ets",
		harmonyRawDir + "/runtime/wasm_exec.js", harmonyRawDir + "/resources/main.wasm",
		harmonyRawDir + "/resources/catalog.bin", harmonyRawDir + "/resources/base.dat",
	} {
		if info, err := os.Stat(filepath.Join(output, path)); err != nil || info.Size() == 0 {
			t.Errorf("missing or empty file %s: %v", path, err)
		}
	}
	for _, path := range []string{"app", "overlay.json", harmonyRawDir + "/runtime/webgpu.js"} {
		if _, err := os.Stat(filepath.Join(output, path)); !os.IsNotExist(err) {
			t.Errorf("unexpected file in exported project: %s", path)
		}
	}
}

func TestHarmonyOSOverlayProtectsPackages(t *testing.T) {
	for _, path := range []string{harmonyLibrary, harmonyRawDir + "/resources/base.dat"} {
		project, host := t.TempDir(), t.TempDir()
		moduleBuildFile(t, project, "host/harmonyos/"+path, "overlay")
		if err := applyHostOverlay(project, BuildPlatformHarmonyOS, host, nil); err == nil || !strings.Contains(err.Error(), "generated by Onix") {
			t.Fatalf("overlay could overwrite %s: %v", path, err)
		}
	}
}

func TestHarmonyOSOptions(t *testing.T) {
	if format, err := normalizedBuildPackageFormat(BuildPlatformHarmonyOS, ""); err != nil || format != BuildPackageHAP {
		t.Fatalf("default package = %q, %v", format, err)
	}
	if !slices.Equal(render.Backends("harmonyos"), []render.Backend{render.BackendVulkan, render.BackendWebGL}) {
		t.Fatal("HarmonyOS should default to Vulkan and offer WebGL")
	}
	for _, name := range []string{"com.game", "a.b.c", "1.game.app", "com..demo", "com.game._dev", "com.demo.a-", "com.demo.game_", "com.demo." + strings.Repeat("a", 120)} {
		options := DefaultBuildOptions("game")
		options.HarmonyBundleName = name
		if _, err := new(moduleBuild).buildHarmonyOS("", options); err == nil || !strings.Contains(err.Error(), "bundle name") {
			t.Errorf("bundle name %q: %v", name, err)
		}
	}
}

func TestHarmonyOSPackaging(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test commands use POSIX shell scripts")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "command line tools")
	sdk := filepath.Join(dir, "sdk")
	if err := os.MkdirAll(sdk, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVECO_SDK_HOME", sdk)
	if _, err := resolveHarmonyTools(root, dir); err == nil || !strings.Contains(err.Error(), "hvigorw") {
		t.Fatalf("missing hvigorw: %v", err)
	}
	for tool, script := range map[string]string{
		"ohpm": `test "$1" = install && touch installed`,
		"hvigorw": `test -f installed
test "$1" = assembleHap
test -d "$DEVECO_SDK_HOME"
case "$*" in *buildMode=release*) ;; *) exit 1 ;; esac
mkdir -p entry/build/default/outputs/default
echo hap >entry/build/default/outputs/default/entry-default-unsigned.hap`,
	} {
		path := filepath.Join(dir, "bin", tool)
		writeBuildTestFile(t, path, "#!/bin/sh\nset -eu\n"+script+"\n")
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tools, err := resolveHarmonyTools(root, "")
	if err != nil {
		t.Fatal(err)
	}
	output, err := tools.assembleHAP(root, BuildOptions{Mode: BuildModeRelease})
	if err != nil || filepath.Base(output) != "entry-default-unsigned.hap" {
		t.Fatalf("package output %q: %v", output, err)
	}
}

func TestHarmonyOSNativeProject(t *testing.T) {
	if os.Getenv("ONIX_HARMONY_GOROOT") == "" || os.Getenv("DEVECO_SDK_HOME") == "" {
		t.Skip("set ONIX_HARMONY_GOROOT and DEVECO_SDK_HOME to exercise the native compiler")
	}
	dir := filepath.Join(t.TempDir(), "demo")
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 640, Height: 480, ModulePath: "example.com/game"}); err != nil {
		t.Fatal(err)
	}
	moduleBuildFile(t, dir, "wrong_target.go", "//go:build !harmonyos || !openharmony || !arm64 || !onix_vulkan || !cgo\n\npackage main\nvar _ = wrongTarget\n")
	moduleBuildFile(t, dir, "sound.go", `package main
import "github.com/onix-engine/onix/audio"
func init() { _ = audio.Resume() }
`)
	options := DefaultBuildOptions(dir)
	options.Platform, options.PackageFormat = BuildPlatformHarmonyOS, BuildPackageProject
	output, err := BuildProject(options)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := elf.Open(filepath.Join(output, harmonyLibrary))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	if lib.Machine != elf.EM_AARCH64 || lib.Type != elf.ET_DYN {
		t.Fatalf("expected arm64 shared library, got %s %s", lib.Machine, lib.Type)
	}
	libs, err := lib.ImportedLibraries()
	if err != nil || !slices.Contains(libs, "libvulkan.so") || !slices.Contains(libs, "libace_ndk.z.so") ||
		!slices.Contains(libs, "libohaudio.so") {
		t.Fatalf("unexpected linked libraries %v: %v", libs, err)
	}
	symbols, err := lib.ImportedSymbols()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vkCreateSurfaceOHOS", "napi_module_register", "OH_NativeXComponent_RegisterOnFrameCallback"} {
		if !slices.ContainsFunc(symbols, func(s elf.ImportedSymbol) bool { return s.Name == name }) {
			t.Errorf("missing import %s", name)
		}
	}
	for _, path := range []string{harmonyRawDir, "app", "native"} {
		if _, err := os.Stat(filepath.Join(output, path)); !os.IsNotExist(err) {
			t.Errorf("unexpected path %s in native export", path)
		}
	}
}
