//go:build onix_no_html_motion

package style

import (
	"testing"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/parse"
)

func TestCascadeWithoutMotion(t *testing.T) {
	root, err := parse.Parse(`<div style="animation: fade 1s; transition: inherit; opacity: .5"></div>`)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := css.Parse(`@keyframes fade { to { opacity: 0 } } div { transition: opacity 1s; width: 12px }`)
	if err != nil {
		t.Fatal(err)
	}
	styles, err := Compute(root, sheet)
	if err != nil {
		t.Fatal(err)
	}
	value := styles[root.Children[0]]
	if value.motion != nil || value.Opacity != Number(.5) || value.Width != LengthPx(12) {
		t.Fatal("expected static width and opacity without motion state")
	}
	if compiledMatcher(sheet).keyframes != nil {
		t.Fatal("disabled motion retained a keyframe index")
	}
}
