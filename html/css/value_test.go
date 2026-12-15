package css

import (
	"reflect"
	"slices"
	"testing"
)

func TestCSSValueIteratorBoundaries(t *testing.T) {
	for _, test := range []struct {
		input     string
		want      []string
		separator ValueSeparator
	}{
		{input: ``, separator: Whitespace, want: nil},
		{input: " \t\n", separator: Commas, want: nil},
		{input: `calc(1px + (2px))  "two words" a\ b`, separator: Whitespace, want: []string{`calc(1px + (2px))`, `"two words"`, `a\ b`}},
		{input: "1px\t2px\r\n3px\f4px", separator: Whitespace, want: []string{"1px", "2px", "3px", "4px"}},
		{input: `rgb(1, 2, 3), "a,b", a\,b,,`, separator: Commas, want: []string{`rgb(1, 2, 3)`, `"a,b"`, `a\,b`, "", ""}},
		{input: `"a\" b" c`, separator: Whitespace, want: []string{`"a\" b"`, "c"}},
		{input: "[x,y],a{b,c},fn(d,e)", separator: Commas, want: []string{"[x,y]", "a{b,c}", "fn(d,e)"}},
		{input: "url(\"a/b c\") center/50% auto", separator: WhitespaceOrSlash, want: []string{"url(\"a/b c\")", "center", "/", "50%", "auto"}},
		{input: "  , ,  ", separator: Commas, want: []string{"", "", ""}},
		{input: " a\\  , b\\ ", separator: Commas, want: []string{"a\\ ", "b\\ "}},
		{input: " a\\ ", separator: Whitespace, want: []string{"a\\ "}},
		{input: "a\\/b/c", separator: WhitespaceOrSlash, want: []string{"a\\/b", "/", "c"}},
	} {
		seq := Values(test.input, test.separator)
		for range 2 {
			if got := slices.Collect(seq); !reflect.DeepEqual(got, test.want) {
				t.Errorf("Values(%q, %v) = %q, want %q", test.input, test.separator, got, test.want)
			}
		}
		// A caller can stop without scanning the remaining tokens.
		count := 0
		for range seq {
			count++
			break
		}
		if count > 1 {
			t.Fatal("iterator ignored early stop")
		}
	}
}

func TestClassTokensUseOnlyHTMLWhitespace(t *testing.T) {
	const classes = " \talpha\rbeta\fnext\nx\u00a0y v\vz  "
	want := []string{"alpha", "beta", "next", "x\u00a0y", "v\vz"}
	if got := slices.Collect(ClassTokens(classes)); !slices.Equal(got, want) {
		t.Fatalf("tokens = %q, want %q", got, want)
	}
	if HasClassToken(classes, "x") || HasClassToken(classes, "v") || HasClassToken(classes, "") || !HasClassToken(classes, "alpha") {
		t.Fatal("class membership did not respect token boundaries")
	}
}

func TestCSSIteratorsDoNotAllocate(t *testing.T) {
	if allocs := testing.AllocsPerRun(100, func() {
		count := 0
		for range ClassTokens("card active selected") {
			count++
		}
		for range Values("url(icon.svg) center/50% auto", WhitespaceOrSlash) {
			count++
		}
		for range Values("rgb(1, 2, 3), blue", Commas) {
			count++
			break
		}
		if count != 9 {
			panic("unexpected CSS component count")
		}
	}); allocs != 0 {
		t.Fatalf("class and CSS value iteration allocated %g objects", allocs)
	}
}
