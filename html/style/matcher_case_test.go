package style

import (
	"slices"
	"testing"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/parse"
)

func TestCompiledMatcherPreservesClassAndIDCase(t *testing.T) {
	stylesheet, err := css.Parse(`#Card.Hero { color: red; }`)
	if err != nil {
		t.Fatalf("parse css: %v", err)
	}
	doc, err := parse.Parse(`<div id="Card" class="Hero"></div>`)
	if err != nil {
		t.Fatalf("parse dom: %v", err)
	}

	compiled := compileStylesheet(stylesheet)
	candidates := slices.Collect(compiled.candidates(doc.Children[0]))
	if len(candidates) != 1 || !css.Match(candidates[0].selector, doc.Children[0], nil, nil) {
		t.Fatalf("case-sensitive selector was not indexed and matched: %#v", candidates)
	}
}
