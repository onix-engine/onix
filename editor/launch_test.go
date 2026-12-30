package editor

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/launchimage"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func TestWorkspaceLaunchSettings(t *testing.T) {
	a := workspaceEditorFixture(t)
	world := ecs.NewWorld()
	a.action("edit.project-settings")
	syncWorkspaceTest(t, a, world)
	workspaceDialogTestEvent(t, a, world, "project-category-launch", "", htmlui.EventClick)
	for _, field := range []string{launchLogoField, launchImageField, "project.launch.background", "project.launch.logoScale", "project.launch.progress.delay"} {
		if a.dialogFields[htmlDialogFieldID("project", field)].Name != field {
			t.Fatalf("missing launch field %s", field)
		}
	}
	workspaceDialogTestEvent(t, a, world, htmlDialogFieldID("project", "project.launch.background"), "#123456", htmlui.EventInput)
	workspaceDialogTestEvent(t, a, world, "project-input-project.launch.progress.style", "bar", htmlui.EventChange)
	workspaceDialogTestEvent(t, a, world, htmlDialogFieldID("project", "project.launch.progress.delay"), "0", htmlui.EventInput)
	workspaceDialogTestEvent(t, a, world, "project-save", "", htmlui.EventClick)
	c := a.Document.Spec.Launch
	if a.modalVisible() || c == nil || c.Background != "#123456" || c.Progress.Style != "bar" || c.Progress.Delay == nil || *c.Progress.Delay != 0 {
		t.Fatalf("launch settings not saved: %+v %s", c, a.status)
	}
	a.action("edit.undo")
	if c := a.Document.Spec.Launch; c != nil && c.Background == "#123456" {
		t.Fatal("undo lost the previous launch screen")
	}
}

func TestGeneratedLaunchScreen(t *testing.T) {
	dir := t.TempDir()
	compiled, err := CreateModuleProject(dir, CreateProjectOptions{Width: 320, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(readPortGeneration(t, dir, "main.go"), []byte("OnixRun(")) {
		t.Fatal("new projects bypass launching")
	}
	c := compiled.Spec.Launch
	if c == nil || c.Logo == "" {
		t.Fatal("new projects need visible launch art")
	}
	src := readPortGeneration(t, dir, "onix_generated.go")
	if !bytes.Contains(src, []byte("//go:embed \"resources/launch/logo.png\"")) {
		t.Fatal("launcher depends on package mount")
	}
	compiled.Spec.Launch.Background = "#112233"
	compiled.Spec.Launch.Progress.Style = "bar"
	compiled.Spec.Launch.Progress.Delay = new(0)
	compiled.Spec.Launch.BackgroundImage = c.Logo
	for _, platform := range []BuildPlatform{BuildPlatformAndroid, BuildPlatformWeb, BuildPlatformWeChat, BuildPlatformIOS} {
		out := t.TempDir()
		if err := writeLaunchArt(dir, out, platform, &compiled.Spec); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"launch_logo", "launch_background"} {
			root := out
			switch platform {
			case BuildPlatformAndroid:
				root = filepath.Join(root, "app/src/main/res/drawable-nodpi")
			case BuildPlatformIOS:
				root = filepath.Join(root, "Assets.xcassets", key+".imageset")
			}
			if _, err := os.Stat(filepath.Join(root, key+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}
	cover := webLaunch(&compiled.Spec)
	if !strings.Contains(cover, "launch_logo.png") || !strings.Contains(cover, "--delay:0ms") || !strings.Contains(cover, "class=\"bar\"") {
		t.Fatal(cover)
	}
	compiled.Spec.Launch.Enabled = new(false)
	if webLaunch(&compiled.Spec) != "" {
		t.Fatal("disabled screen generated web markup")
	}
}

func TestLaunchValidation(t *testing.T) {
	dir := t.TempDir()
	_, err := CreateModuleProject(dir, CreateProjectOptions{Width: 320, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{`"logo":"../a.png"`, `"backgroundImage":"absent.png"`, `"fit":"invalid"`, `"background":"unknown"`, `"logoScale":2`, `"progress":{"delay":-10}`, `"progress":{"style":"invalid"}`} {
		moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","scenes":["main.json"],"launch":{`+invalid+`}}`)
		if _, err := CheckModuleProject(dir); err == nil || !strings.Contains(err.Error(), "launch") {
			t.Fatalf("invalid %s: %v", invalid, err)
		}
	}
}

func TestLaunchWindowPreservesOptions(t *testing.T) {
	var out strings.Builder
	writeLaunchWindow(&out, project.WindowConfig{Vsync: new(false), FPS: new(0), Title: "Sample \"game\"", Width: 720, Height: 480})
	for _, value := range []string{"Vsync:new(false)", "FPS:new(0)", `Title:"Sample \"game\""`, "Width:720", "Height:480"} {
		if !strings.Contains(out.String(), value) {
			t.Fatal(out.String())
		}
	}
}

func TestLaunchReleaseLogoSelection(t *testing.T) {
	dir := t.TempDir()
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 320, Height: 480}); err != nil {
		t.Fatal(err)
	}
	build, err := collectModuleBuild(dir, BuildModeRelease)
	if err != nil {
		t.Fatal(err)
	}
	check := func(platform BuildPlatform, want bool) {
		t.Helper()
		build.omitted.packedLaunchLogo = ""
		if err := build.prepareLaunchLogo(platform, render.BackendOpenGL); err != nil {
			t.Fatal(err)
		}
		if got := build.omitted.packedLaunchLogo != ""; got != want {
			t.Fatalf("packed logo for %s = %t, want %t", platform, got, want)
		}
	}
	check(BuildPlatformWeb, false)
	check(BuildPlatformAndroid, false)
	check(BuildPlatformLinux, true)
	pixels, err := launchimage.Unpack(build.omitted.packedLaunchLogo)
	if err != nil {
		t.Fatal(err)
	}
	data := readPortGeneration(t, dir, "resources/launch/logo.png")
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	expected := graphics.PremultipliedRGBA8(img)
	if pixels.Rect != expected.Rect || !bytes.Equal(pixels.Pix, expected.Pix) {
		t.Fatal("release logo differs from original")
	}
	build.inputs.Spec.Window.Icon = "launch/logo.png"
	check(BuildPlatformLinux, false)
	check(BuildPlatformWindows, false)
	build.inputs.Spec.Window.Icon = ""
	build.inputs.Spec.Launch.BackgroundImage = "bg.png"
	check(BuildPlatformLinux, false)
	build.inputs.Spec.Launch.BackgroundImage = ""
	build.inputs.ImageDecoders = []project.ImageDecoderID{project.ImageDecoderPNG}
	check(BuildPlatformLinux, false)
}

func TestLaunchReleaseLinking(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles release binaries")
	}
	dir := t.TempDir()
	if _, err := CreateModuleProject(dir, CreateProjectOptions{Width: 320, Height: 480}); err != nil {
		t.Fatal(err)
	}
	inspect := func(overlay string, omitted ...string) {
		t.Helper()
		binary := filepath.Join(t.TempDir(), "game")
		args := []string{"build", "-p", "2", "-mod=mod", "-buildvcs=false", "-trimpath", "-tags", "onix_release"}
		if overlay != "" {
			args = append(args, "-overlay", overlay)
		}
		cmd := exec.Command("go", append(args, "-o", binary, ".")...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("release build: %v\n%s", err, output)
		}
		symbols, err := exec.Command("go", "tool", "nm", binary).CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range omitted {
			if bytes.Contains(symbols, []byte(engineModule+name)) {
				t.Errorf("unexpected linked symbol %s", name)
			}
		}
	}
	build, err := collectModuleBuild(dir, BuildModeRelease)
	if err != nil {
		t.Fatal(err)
	}
	if err := build.prepareLaunchLogo(BuildPlatformLinux, render.BackendOpenGL); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	layout := projectBuildLayout{BaseDir: stage, AppDir: filepath.Join(stage, "app"), omitted: build.omitted}
	if err := layout.writeBuildOverlay(dir, BuildModeRelease, make(map[string]string)); err != nil {
		t.Fatal(err)
	}
	inspect(layout.OverlayPath, "/images/png.(*decoder).readImagePass", "/window.loadIconAs")
	moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","scenes":["main.json"],"launch":{"enabled":false,"logo":"launch/logo.png"}}`)
	if _, err := GenerateModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(readPortGeneration(t, dir, "onix_generated.go"), []byte("go:embed")) {
		t.Fatal("disabled launch retained artwork")
	}
	inspect("", "/module.(*ScenePreloader).AdvanceFor", ".(*moduleLaunch).advance", "/internal/launchimage.Unpack")
	moduleBuildFile(t, dir, "main.go", `package main
import "github.com/onix-engine/onix"
func main() { a:=onix.NewApp(); a.SetWindowSize(320, 480); _ = a.Run() }`)
	inspect("", "/module.(*ScenePreloader).AdvanceFor", "/module.(*SceneManager).BeginPreload", ".(*moduleLaunch).advance")
}

func TestLaunchDisabledAndroid(t *testing.T) {
	config := androidProjectConfig{
		HostDir: t.TempDir(), NativePkgDir: t.TempDir(), SDKPath: t.TempDir(),
		JavaPackage: "dev.onix.demo", JavaPackagePath: filepath.Join("dev", "onix", "demo"),
	}
	spec := project.ProjectSpec{Launch: &project.LaunchConfig{Enabled: new(false)}}
	if err := generateAndroidProject(config, render.BackendOpenGL, t.TempDir(), spec); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(config.HostDir, "app/src/main/java", config.JavaPackagePath)
	if _, err := os.Stat(filepath.Join(dir, "LaunchView.java")); !os.IsNotExist(err) {
		t.Fatal("disabled launch still ships LaunchView")
	}
	activity := readPortGeneration(t, dir, "MainActivity.java")
	if bytes.Contains(activity, []byte("LaunchView")) || !bytes.Contains(activity, []byte("attachGame(rootView);")) {
		t.Fatal("disabled launch must attach the game directly")
	}
}
