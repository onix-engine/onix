package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/onix-engine/onix/render"
)

func TestReleaseTextOmissions(t *testing.T) {
	dir := moduleBuildFixture(t)
	const opt = `"staticScene":{"omitUnusedCFFGlyphs":true,"omitUnusedTextLayout":true},"staticHTML":true`
	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"face":{"kind":"font","path":"face.ttf"},"page":{"kind":"html","path":"page.html"}},"components":{"html":{"resource":"page","font":"face"}}}`)
	moduleBuildFile(t, dir, "asset/page.html", "<button>Play</button>")
	font, err := os.ReadFile("../examples/2048/resources/game/fonts/NotoSansSC-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	moduleBuildFile(t, dir, "asset/face.ttf", string(font))
	check := func(mode BuildMode, noCFF, noLayout bool) {
		t.Helper()
		build, err := collectModuleBuild(dir, mode)
		if err != nil {
			t.Fatal(err)
		}
		tags := build.omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_cff_glyphs") != noCFF || slices.Contains(tags, "onix_no_text_layout") != noLayout {
			t.Fatalf("%s tags %v, want CFF omitted %t and general layout omitted %t", mode, tags, noCFF, noLayout)
		}
	}
	check(BuildModeRelease, false, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+opt+`,"dynamicPackages":true}`)
	check(BuildModeRelease, false, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+opt+`}`)
	check(BuildModeDebug, false, false)
	check(BuildModeRelease, true, true)
	for _, page := range []string{"<textarea></textarea>", "<input>", "<select></select>", "<script></script>"} {
		moduleBuildFile(t, dir, "asset/page.html", page)
		check(BuildModeRelease, true, false)
	}
	moduleBuildFile(t, dir, "asset/page.html", "<p>Score</p>")
	moduleBuildFile(t, dir, "a/mod.json", `{"components":{"text":{"value":"Native"}}}`)
	check(BuildModeRelease, true, false)
	moduleBuildFile(t, dir, "a/mod.json", "{}")
	// A filename alone cannot prove a font uses TrueType outlines.
	for _, header := range []string{"OTTO", "ttcf", "wOF2", "unknown", "\x00\x01\x00\x00\x00\x01"} {
		moduleBuildFile(t, dir, "asset/face.ttf", header)
		check(BuildModeRelease, false, true)
	}
}

func TestStaticScenePNGGlyphBuildTag(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	check := func(mode BuildMode, want bool) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		tags := omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_png_glyphs") != want {
			t.Fatalf("%s tags %v, want PNG glyphs omitted %t", mode, tags, want)
		}
	}
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{"omitPNGGlyphs":true}}`)
	check(BuildModeRelease, true)
	check(BuildModeRelease, true)
	check(BuildModeDebug, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{"omitPNGGlyphs":true},"dynamicPackages":true}`)
	check(BuildModeRelease, false)
}

func TestStaticSceneUltraHDRBuildTag(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	check := func(mode BuildMode, wantOmitted bool) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		tags := omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_ultra_hdr") != wantOmitted {
			t.Fatalf("%s tags %v, want Ultra HDR omitted %t", mode, tags, wantOmitted)
		}
	}
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{}}`)
	check(BuildModeRelease, true)
	check(BuildModeRelease, true) // Cached resource package.
	check(BuildModeDebug, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{"ultraHDR":true}}`)
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{},"dynamicPackages":true}`)
	check(BuildModeRelease, false)

	// Only the second registered scene instantiates this camera's module.
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{}}`)
	moduleBuildFile(t, dir, "asset/mod.json", `{"space":"world","elements":[{"id":"camera","components":{"camera":{"fov":1,"near":0.1,"clearColor":"#000000","environment":{"path":"sky.JpEg"}}}}]}`)
	moduleBuildFile(t, dir, "asset/sky.JpEg", "packaged panorama")
	check(BuildModeRelease, false)
}

func TestStaticSceneReleaseBuildTags(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := filepath.Join(t.TempDir(), "resources")
	var omitted buildOmissions
	build := func(mode BuildMode, noOutputs, noLists bool) {
		t.Helper()
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		tags := omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_render_outputs") != noOutputs || slices.Contains(tags, "onix_no_paint_lists") != noLists {
			t.Fatalf("%s tags %v, want outputs omitted %t and lists omitted %t", mode, tags, noOutputs, noLists)
		}
	}
	build(BuildModeRelease, false, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{}}`)
	build(BuildModeRelease, true, true)
	build(BuildModeRelease, true, true) // Resource cache hit.
	build(BuildModeDebug, false, false)

	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{"paintLists":true}}`)
	build(BuildModeRelease, true, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{"renderOutputs":true}}`)
	build(BuildModeRelease, false, true)

	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{}}`)
	// The asset module is only referenced by the second scene.
	moduleBuildFile(t, dir, "asset/mod.json", `{"slots":{"caption":{"type":"visual"}}}`)
	build(BuildModeRelease, false, true)
	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"face":{"kind":"font","path":"face.ttf"}}}`)
	moduleBuildFile(t, dir, "asset/face.ttf", "fixture font")
	build(BuildModeRelease, false, true)
	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"page":{"kind":"html","path":"page.html"}},"elements":[{"id":"panel","components":{"html":{"resource":"page"}}}]}`)
	moduleBuildFile(t, dir, "asset/page.html", "<p>hello</p>")
	build(BuildModeRelease, true, false)

	moduleBuildFile(t, dir, "asset/mod.json", `{}`)
	moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","scenes":["main.json","game.json"],"engine":{"features":["render2d","input2d","ui-markdown"],"resources":["font"]}}`)
	build(BuildModeRelease, false, false)
}

func TestStaticSceneDefaultSpriteLayers(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := filepath.Join(t.TempDir(), "resources")
	const optIn = `"staticScene":{"omitUnusedSpriteLayers":true}`
	build := func(mode BuildMode, wantOmitted bool) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		tags := omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_default_sprite_layers") != wantOmitted {
			t.Fatalf("%s tags %v, want default sprite layers omitted %t", mode, tags, wantOmitted)
		}
	}
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticScene":{}}`)
	build(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+optIn+`}`)
	build(BuildModeDebug, false)
	build(BuildModeRelease, true)
	build(BuildModeRelease, true) // Cached resource package.

	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"page":{"kind":"html","path":"page.html"}}}`)
	moduleBuildFile(t, dir, "asset/page.html", "<p>hello</p>")
	build(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+optIn+`,"staticHTML":true}`)
	build(BuildModeRelease, true)
	moduleBuildFile(t, dir, "asset/page.html", "<picture><img></picture>")
	build(BuildModeRelease, false)
	moduleBuildFile(t, dir, "asset/page.html", "<script></script>")
	build(BuildModeRelease, false)

	moduleBuildFile(t, dir, "asset/mod.json", `{"elements":[{"id":"control","components":{"layout":{}}}]}`)
	build(BuildModeRelease, false)
	moduleBuildFile(t, dir, "asset/mod.json", `{}`)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+optIn+`}`)
	for _, feature := range []string{"ui-html", "ui-widgets", "ui-controls", "ui-markdown"} {
		moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","engine":{"features":["render2d","input2d","`+feature+`"]}}`)
		build(BuildModeRelease, false)
	}
}

func TestReleaseMarkdownHighlightingBuildTag(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	var omitted buildOmissions
	check := func(mode BuildMode, want bool) {
		t.Helper()
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		tags := omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_markdown_highlighting") != want {
			t.Fatalf("%s tags %v, want plain Markdown %t", mode, tags, want)
		}
	}
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{"omitMarkdownHighlighting":true}`)
	check(BuildModeRelease, true)
	check(BuildModeRelease, true)
	check(BuildModeDebug, false)
}

func TestStaticSceneEffectSnapshots(t *testing.T) {
	dir := moduleBuildFixture(t)
	check := func(mode BuildMode, want bool) {
		t.Helper()
		build, err := collectModuleBuild(dir, mode)
		if err != nil {
			t.Fatal(err)
		}
		tags := build.omitted.buildTags(render.BackendOpenGL)
		if slices.Contains(tags, "onix_no_effect_snapshots") != want {
			t.Fatalf("%s: tags %v, want effect snapshots omitted %t", mode, tags, want)
		}
	}
	const opt = `"staticScene":{"omitUnusedEffectSnapshots":true}`
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+opt+`,"dynamicPackages":true}`)
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+opt+`}`)
	check(BuildModeDebug, false)
	check(BuildModeRelease, true)
	for _, feature := range []string{"particles2d", "tilemaps2d", "spine2d"} {
		moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","engine":{"features":["render2d","input2d","`+feature+`"]}}`)
		check(BuildModeRelease, false)
	}
}
