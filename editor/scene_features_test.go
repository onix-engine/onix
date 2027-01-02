package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaticSceneUIOmissions(t *testing.T) {
	dir := moduleBuildFixture(t)
	const opts = `"staticScene":{"omitUnusedUILayout":true,"omitUnusedUIScroll":true}`
	const static = `{` + opts + `,"staticHTML":true}`
	const page = `{"resources":{"page":{"kind":"html","path":"page.html"}},"components":{"html":{"resource":"page"}}}`
	moduleBuildFile(t, dir, "asset/mod.json", page)
	moduleBuildFile(t, dir, "asset/page.html", "<button>Move</button>")
	check := func(mode BuildMode, config string, layout, scroll bool) {
		t.Helper()
		moduleBuildFile(t, dir, "resources/packages.json", config)
		build, err := collectModuleBuild(dir, mode)
		if err != nil {
			t.Fatal(err)
		}
		source := build.omitted.featureSources()["internal/uifeatures/features.go"]
		if (source != "") != (layout || scroll) || strings.Contains(source, "NativeLayout = false") != layout ||
			strings.Contains(source, "Scroll = false") != scroll {
			t.Fatalf("%s %s: want layout omitted %t, scroll omitted %t, got %q", mode, config, layout, scroll, source)
		}
	}
	check(BuildModeDebug, static, false, false)
	check(BuildModeRelease, `{"staticScene":{},"staticHTML":true}`, false, false)
	check(BuildModeRelease, `{`+opts+`,"staticHTML":true,"dynamicPackages":true}`, false, false)
	check(BuildModeRelease, `{`+opts+`}`, true, false)
	check(BuildModeRelease, `{"staticScene":{"omitUnusedUILayout":true},"staticHTML":true}`, true, false)
	check(BuildModeRelease, `{"staticScene":{"omitUnusedUIScroll":true},"staticHTML":true}`, false, true)
	check(BuildModeRelease, static, true, true)
	for _, source := range []string{
		`<style>.later {overflow:auto}</style>`, `<div style="position:sticky"></div>`,
		"<textarea></textarea>", "<select></select>", "<script></script>",
	} {
		moduleBuildFile(t, dir, "asset/page.html", source)
		check(BuildModeRelease, static, true, false)
	}
	// Only the second scene uses this layout. An unused module has no effect.
	moduleBuildFile(t, dir, "asset/mod.json", `{"elements":[{"id":"panel","components":{"layout":{}}}]}`)
	check(BuildModeRelease, static, false, false)
	moduleBuildFile(t, dir, "unused/mod.json", `{"components":{"layout":{}}}`)
	moduleBuildFile(t, dir, "asset/mod.json", page)
	moduleBuildFile(t, dir, "asset/page.html", "<button>Move</button>")
	check(BuildModeRelease, static, true, true)
	for _, feature := range []string{"ui-widgets", "ui-controls", "ui-markdown", "webview"} {
		moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","engine":{"features":["render2d","input2d","`+feature+`"]}}`)
		check(BuildModeRelease, static, false, false)
	}
}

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
		omitted := build.omitted
		if omitted.omitCFFGlyphs != noCFF || omitted.omitTextLayout != noLayout {
			t.Fatalf("%s omissions %+v, want CFF omitted %t and general layout omitted %t", mode, omitted, noCFF, noLayout)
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

func TestStaticScenePNGGlyph(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	check := func(mode BuildMode, want bool) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		if omitted.omitPNGGlyphs != want {
			t.Fatalf("%s omissions %+v, want PNG glyphs omitted %t", mode, omitted, want)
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

func TestStaticSceneUltraHDR(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	check := func(mode BuildMode, wantOmitted bool) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		if omitted.omitUltraHDR != wantOmitted {
			t.Fatalf("%s omissions %+v, want Ultra HDR omitted %t", mode, omitted, wantOmitted)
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

func TestStaticSceneReleaseFeatures(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := filepath.Join(t.TempDir(), "resources")
	var omitted buildOmissions
	build := func(mode BuildMode, noOutputs, noLists bool) {
		t.Helper()
		_, _, err := writeModuleResourcePackages(dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		if omitted.renderOutputs != noOutputs || omitted.paintLists != noLists {
			t.Fatalf("%s omissions %+v, want outputs omitted %t and lists omitted %t", mode, omitted, noOutputs, noLists)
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
		_, _, err := writeModuleResourcePackages(dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		if omitted.defaultSpriteLayers != wantOmitted {
			t.Fatalf("%s omissions %+v, want default sprite layers omitted %t", mode, omitted, wantOmitted)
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

func TestReleaseMarkdownHighlighting(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	var omitted buildOmissions
	check := func(mode BuildMode, want bool) {
		t.Helper()
		_, _, err := writeModuleResourcePackages(dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		if omitted.omitMarkdownHighlighting != want {
			t.Fatalf("%s omissions %+v, want plain Markdown %t", mode, omitted, want)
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
		omitted := build.omitted
		if omitted.omitEffectSnapshots != want {
			t.Fatalf("%s: omissions %+v, want effect snapshots omitted %t", mode, omitted, want)
		}
	}
	const opt = `"staticScene":{"omitUnusedEffectSnapshots":true}`
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+opt+`,"dynamicPackages":true}`)
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+opt+`}`)
	check(BuildModeDebug, false)
	check(BuildModeRelease, true)
	for _, feature := range []string{"particles2d", "tilemaps2d", "rigby2d"} {
		moduleBuildFile(t, dir, "resources/project.json", `{"entry":"main.json","engine":{"features":["render2d","input2d","`+feature+`"]}}`)
		check(BuildModeRelease, false)
	}
}
