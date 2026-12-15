package layout

import (
	"strings"
	"testing"

	"github.com/onix-engine/onix/html/style"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestInlineBlockWidthConstraintsUseContainingBlock(t *testing.T) {
	for rule, width := range map[string]float64{"max-width:100%": 240, "max-width:50%": 120, "width:50%": 120} {
		t.Run(rule, func(t *testing.T) {
			_, _, _, boxes := tableFixture(t, `<p id="host"><code id="code">`+strings.Repeat("game-common/app/", 8)+`</code></p>`, `#host{width:240px}#code{display:inline-block;box-sizing:border-box;padding:2px 6px;white-space:pre-wrap;overflow-wrap:break-word;`+rule+`}`)
			code := boxes["code"]
			if !closeFloat(code.BorderBox().Width, width) {
				t.Fatalf("inline width=%g, want %g", code.BorderBox().Width, width)
			}
			if len(code.TextFragments) < 2 || code.TextFragments[len(code.TextFragments)-1].Line == 0 {
				t.Fatal("constrained inline block did not wrap")
			}
		})
	}
}

func TestInlineBlockInsideInlineFormatting(t *testing.T) {
	root, styles, face := retainedFixture(t, `<p id="message"><strong>初阳果（<em><code id="number" style="display:inline-block;padding:1px 6px">61041</code></em>）现在要求 2 级。<span hidden><code id="hidden" style="display:inline-block">00000</code></span></strong></p>`)
	t.Cleanup(func() { _ = face.Close() })
	message := retainedNode(root, "message")
	number := retainedNode(root, "number")
	check := func(t *testing.T, box *Box, digits string) {
		t.Helper()
		if box == nil || box.Node != message || len(box.Children) != 1 || box.Children[0].Node != number {
			t.Fatal("expected the visible inline block inside the paragraph")
		}
		code := box.Children[0]
		if len(code.TextFragments) != 1 || code.TextFragments[0].Text != digits || len(code.TextFragments[0].Glyphs) != len(digits) {
			t.Fatal("the inline block's digits did not reach the text layout")
		}
	}
	t.Run("initial", func(t *testing.T) {
		box, err := BuildWithFonts(root, styles, face, nil, 320, 200)
		if err != nil {
			t.Fatal(err)
		}
		check(t, box.Children[0], "61041")
	})
	t.Run("retained", func(t *testing.T) {
		var cache Cache
		updateRetained(t, &cache, root, styles, face, nil, true)
		check(t, cache.BoxForNode(message), "61041")
		number.Children[0].Data = "61042"
		updateRetained(t, &cache, root, styles, face, number.Children, false)
		check(t, cache.BoxForNode(message), "61042")
	})
}

func TestInlineBlockPaddedReflowDoesNotAllocate(t *testing.T) {
	root, styles, face := retainedFixture(t, `<p style="width:240px"><code id="code" style="display:inline-block;max-width:100%;box-sizing:border-box;padding:2px 6px;white-space:pre-wrap;overflow-wrap:break-word">`+strings.Repeat("game-common/app/", 8)+`</code> after</p>`)
	t.Cleanup(func() { _ = face.Close() })
	var cache Cache
	code := retainedNode(root, "code")
	dirty := []*uinode.Node{code}
	updateRetained(t, &cache, root, styles, face, nil, true)
	mutable := styles.Exclusive(code)
	if allocations := testing.AllocsPerRun(50, func() {
		for _, padding := range [...]float64{8, 6} {
			mutable.Padding.Left, mutable.Padding.Right = style.LengthPx(padding), style.LengthPx(padding)
			if _, err := cache.Update(root, styles, face, face, 320, 200, dirty, nil, false, false); err != nil {
				panic(err)
			}
		}
	}); allocations != 0 {
		t.Fatalf("warm padded inline layout allocated %g objects", allocations)
	}
}
