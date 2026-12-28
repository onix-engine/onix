package editor

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onix-engine/onix/resource"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func TestStaticHTMLFeatureDetection(t *testing.T) {
	for _, tc := range []struct {
		page string
		used htmlFeatures
	}{
		{`<button type="button" disabled>Undo</button>`, 0},
		{`<input type="button" value="Undo">`, htmlForms},
		{`<input type="password">`, htmlForms | htmlTextEditing},
		{`<textarea></textarea>`, htmlTextEditing},
		{`<button style="display:flex">Move</button><input type="checkbox">`, htmlForms},
		{`<form><button type="reset">Reset</button></form>`, htmlForms},
		{`<style>.clip {overflow-x:hidden}</style>`, htmlOverflow},
		{`<div style="position:sticky"></div>`, htmlOverflow},
		{`<select multiple hidden><option>One</option></select>`, htmlSelect},
		{`<picture><img hidden></picture>`, htmlImageSize},
		{`<input type="image">`, htmlForms | htmlImageSize},
		{`<div style="width:C&#65;LC(100% - 2px)">`, htmlCalc},
		{`<style>@media print{.hidden {line-height:ReVeRt-LaYeR}}</style>`, htmlWideKeywords},
		{`<p style="color:inherit; margin:initial; font:unset">`, htmlWideKeywords},
		{`<input type="unknown">`, htmlTextEditing | htmlForms},
		{`<textarea hidden></textarea><div contenteditable></div>`, htmlTextEditing},
		{`<table hidden><tr><td>1</td></tr></table>`, htmlTable},
		{`<span style="FL&#x4f;AT: right"></span>`, htmlFloat},
		{`<style>@media print { .later { clear: both } }</style>`, htmlFloat},
		{`<div style="display:flow-root"></div>`, 0},
		{`<section style="display:inline-gr&#x69;d"></section>`, htmlGrid},
		{`<style>@media (width > 1200px) { .later { display: inline-grid; transition: transform 1s } }</style>`, htmlGrid | htmlMotion | htmlComposite | htmlTransform},
		{`<style>@keyframes fade { to {opacity: 0} } .later { display:table }</style>`, htmlTable | htmlMotion | htmlComposite},
		{`<div style="OPAC&#x49;TY:0.5"><span>Text</span></div>`, htmlComposite},
		{`<div style="transition:200ms ease"></div>`, htmlMotion | htmlComposite},
		{`<style>@keyframes turn { to { transform:rotate(1rad) } }</style>`, htmlMotion | htmlTransform},
		{`<style>div {display: var(--layout)}</style>`, htmlCSSFeatures},
		{`<div style="background:LINEAR-GRADIENT(red,blue)"></div>`, htmlGradient | htmlBackgroundLayers},
		{`<div style="background: #123; background-color: red"></div>`, 0},
		{`<style>div{background:rgba(0,0,0,.5)} p{background:url(a.png) center}</style>`, htmlBackgroundLayers},
		{`<img style="object-position:left">`, htmlBackgroundLayers | htmlImageSize},
		{`<style>@media (width > 800px) { .later:hover { box-shadow: 0 1px 2px black } }</style>`, htmlBoxShadow},
		{`<button style="filter:drop-shadow(0 2px 1px red)">Go</button>`, htmlFilter | htmlComposite},
		{`<svg><defs><filter id="blur"><feGaussianBlur stdDeviation="2"/></filter></defs></svg>`, htmlFilter | htmlComposite},
		{`<link rel="stylesheet" href="https://example.org/theme.css">`, allHTMLFeatures},
	} {
		omitted := allHTMLFeatures
		omitted.inspectDocument(tc.page)
		if used := allHTMLFeatures &^ omitted; used != tc.used {
			t.Errorf("%s: detected %04b, want %04b", tc.page, used, tc.used)
		}
	}
}

func TestReleaseHTMLFeaturesFollowPackagedResources(t *testing.T) {
	dir := moduleBuildFixture(t)
	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"page":{"kind":"html","path":"page.html"}}}`)
	moduleBuildFile(t, dir, "asset/page.html", "<button>play</button>")
	moduleBuildFile(t, dir, "asset/theme.css", ".alternate {display:grid}")
	output := filepath.Join(t.TempDir(), "resources")
	build := func(mode BuildMode, want htmlFeatures) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, dir, output, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		if omitted.html != want {
			t.Fatalf("%s: omitted %04b, want %04b", mode, omitted.html, want)
		}
		source := omitted.featureSources()["internal/htmlfeatures/features.go"]
		for name, feature := range map[string]htmlFeatures{
			"Composite": htmlComposite, "Float": htmlFloat, "Images": htmlImageSize,
			"Calc": htmlCalc, "WideKeywords": htmlWideKeywords,
		} {
			if strings.Contains(source, name+" = false") != (want&feature != 0) {
				t.Fatalf("%s: wrong %s support in %s", mode, name, source)
			}
		}
	}
	build(BuildModeRelease, 0)
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticHTML":true,"keep":["asset/theme.css"]}`)
	build(BuildModeDebug, 0)
	build(BuildModeRelease, allHTMLFeatures&^htmlGrid)
	build(BuildModeRelease, allHTMLFeatures&^htmlGrid)
	moduleBuildFile(t, dir, "asset/page.html", "<textarea></textarea><select><option>One</option></select>")
	moduleBuildFile(t, dir, "asset/theme.css", ".later {display:grid; background:linear-gradient(red, blue); filter:blur(1px); float:left}")
	build(BuildModeRelease, allHTMLFeatures&^(htmlGrid|htmlTextEditing|htmlSelect|htmlGradient|htmlFilter|htmlFloat|htmlComposite|htmlBackgroundLayers))
	moduleBuildFile(t, dir, "asset/page.html", "<img hidden>")
	moduleBuildFile(t, dir, "asset/theme.css", ".later {width:calc(100% - 1px);color:inherit}")
	build(BuildModeRelease, allHTMLFeatures&^(htmlImageSize|htmlCalc|htmlWideKeywords))
	moduleBuildFile(t, dir, "resources/packages.json", `{"staticHTML":true,"dynamicPackages":true}`)
	build(BuildModeRelease, 0)
}

func TestPackagedHTMLIncludesCompiledCompanion(t *testing.T) {
	dir := moduleBuildFixture(t)
	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"page":{"kind":"html","path":"page.ui"}}}`)
	moduleBuildFile(t, dir, "asset/page.ui", `<style>p {display:flex}</style><p>Hello</p>`)
	out := t.TempDir()
	for _, run := range []struct {
		mode BuildMode
		omit bool
	}{{BuildModeRelease, false}, {BuildModeRelease, true}, {BuildModeRelease, true}, {BuildModeDebug, true}, {BuildModeRelease, false}} {
		mode := run.mode
		moduleBuildFile(t, dir, "resources/packages.json", fmt.Sprintf(`{"precompileHTML":true,"omitHTMLSource":%t,"packages":[{"name":"pages","include":["asset/page.ui"]}]}`, run.omit))
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Mode: mode, Platform: BuildPlatformLinux, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		manager, err := resource.OpenManager(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := manager.Load("pages"); err != nil {
			t.Fatal(err)
		}
		source, sourceErr := manager.ReadFile("asset/page.ui")
		wantOmitted := run.omit && mode == BuildModeRelease
		if omitted.omitHTMLSource != wantOmitted || wantOmitted && !errors.Is(sourceErr, fs.ErrNotExist) || !wantOmitted && (sourceErr != nil || len(source) == 0) {
			t.Fatalf("mode %s omit=%t: source %q, %v, omissions %+v", mode, run.omit, source, sourceErr, omitted)
		}
		packed, err := manager.ReadFile("asset/page.ui" + htmlui.CompiledDocumentSuffix)
		if mode == BuildModeDebug {
			if !errors.Is(err, fs.ErrNotExist) || omitted.html != 0 {
				t.Fatalf("debug companion: %v, omissions %v", err, omitted)
			}
		} else {
			if err != nil || omitted.html&htmlSourceParser == 0 {
				t.Fatalf("release companion: %v, omissions %v", err, omitted)
			}
			if _, err := htmlui.OpenCompiledDocument(packed); err != nil {
				t.Fatal(err)
			}
		}
		if err := manager.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStaticHTMLCSSParserFollowsCompiledPages(t *testing.T) {
	dir := moduleBuildFixture(t)
	out := t.TempDir()
	moduleBuildFile(t, dir, "asset/mod.json", `{"resources":{"page":{"kind":"html","path":"page.ui"},"other":{"kind":"html","path":"other.html"}}}`)
	moduleBuildFile(t, dir, "asset/page.ui", `<style>button:hover{padding:1px 2px;color:red;cursor:pointer}</style><button>Go</button>`)
	moduleBuildFile(t, dir, "asset/other.html", `<p>hello</p>`)
	check := func(mode BuildMode, want bool) {
		t.Helper()
		var omitted buildOmissions
		_, _, err := writeModuleResourcePackages(dir, dir, out, resourcePackageOptions{Platform: BuildPlatformLinux, Mode: mode, omitted: &omitted})
		if err != nil {
			t.Fatal(err)
		}
		source := omitted.featureSources()["internal/htmlfeatures/features.go"]
		if strings.Contains(source, "StaticCSS = true") != want {
			t.Fatalf("%s: features %s, want static CSS %t", mode, source, want)
		}
	}
	const base = `"staticHTML":true,"precompileHTML":true`
	const config = base + `,"omitUnusedCSSParser":true`
	moduleBuildFile(t, dir, "resources/packages.json", `{`+base+`}`)
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+config+`,"dynamicPackages":true}`)
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "asset/theme.css", `p{color:red}`)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+config+`,"keep":["asset/theme.css"]}`)
	check(BuildModeRelease, false)
	moduleBuildFile(t, dir, "resources/packages.json", `{`+config+`}`)
	check(BuildModeDebug, false)
	check(BuildModeRelease, true)
	check(BuildModeRelease, true)
	for _, page := range []string{
		`<style>p{font-size:2em}</style>`,
		`<style>p{color:color-mix(in srgb,currentcolor,red)}</style>`,
		`<style>p{width:invalid}</style>`,
		`<style>@keyframes slide{to{opacity:0}}</style>`,
		`<p style="color:red">Hello</p>`, `<script></script>`,
	} {
		moduleBuildFile(t, dir, "asset/other.html", page)
		check(BuildModeRelease, false)
		check(BuildModeRelease, false) // Cache hits must preserve a fallback from any page.
	}
}
