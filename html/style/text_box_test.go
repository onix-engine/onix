package style

import (
	"testing"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/parse"
)

func TestTextBoxEdgesCascadeAndInherit(t *testing.T) {
	document, err := parse.Parse(`<html><body><div id="parent"><span id="child"></span><span id="inherit"></span><span id="reset"></span><span id="invalid"></span></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := css.Parse(`#parent{text-box-trim:trim-both;text-box-edge:cap alphabetic}#inherit{text-box-trim:inherit}#reset{text-box-trim:unset;text-box-edge:initial}#invalid{text-box-trim:invalid;text-box-edge:cap}`)
	if err != nil {
		t.Fatal(err)
	}
	styles, err := Compute(document, sheet)
	if err != nil {
		t.Fatal(err)
	}
	for node, computed := range styles {
		id, _ := node.Attr("id")
		wantTrim, wantEdge := "none", "cap alphabetic"
		switch id {
		case "parent", "inherit":
			wantTrim = "trim-both"
		case "reset":
			wantEdge = "auto"
		case "child", "invalid":
		default:
			continue
		}
		if computed.TextBoxTrim.Keyword != wantTrim || computed.TextBoxEdge.Keyword != wantEdge {
			t.Errorf("%s: trim=%v edge=%v, want %s / %s", id, computed.TextBoxTrim, computed.TextBoxEdge, wantTrim, wantEdge)
		}
	}
}

func TestTextBoxEdgeTokens(t *testing.T) {
	for input, want := range map[string]string{
		"  AUTO ": "auto", "text": "text", "Cap\t ALPHABETIC": "cap alphabetic",
		"ex\ntext": "ex text", "text\ftext": "text text",
		"cap": "", "cap\u00a0text": "", "auto text": "", "ex text text": "",
	} {
		got, err := parseTextBoxEdge(input)
		if (err != nil) != (want == "") || got.Keyword != want {
			t.Errorf("parseTextBoxEdge(%q) = %q, %v", input, got.Keyword, err)
		}
	}
	if n := testing.AllocsPerRun(50, func() { _, _ = parseTextBoxEdge("cap alphabetic") }); n != 0 {
		t.Fatalf("text-box-edge allocated %g times", n)
	}
}
