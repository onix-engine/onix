package style

import (
	"testing"

	"github.com/onix-engine/onix/html/css"
)

func TestMutationDependenciesSeparateLocalSiblingRules(t *testing.T) {
	stylesheet, err := css.Parse(`.trigger + .target, li:not(:nth-child(2)) { color: red; }`)
	if err != nil {
		t.Fatalf("parse css: %v", err)
	}
	cache := MutationCache{}
	if cache.NeedsDocumentStyle(stylesheet) {
		t.Fatal("sibling and positional selectors should not force document style recomputation")
	}
	if !cache.NeedsSiblingStyle(stylesheet) {
		t.Fatal("sibling and positional selectors need sibling-aware invalidation")
	}
}

func TestContainerQueriesUseMeasuredLayoutInvalidation(t *testing.T) {
	stylesheet, err := css.Parse(`@container (min-width: 200px) { .target { color: red; } }`)
	if err != nil {
		t.Fatalf("parse css: %v", err)
	}
	cache := MutationCache{}
	if cache.NeedsDocumentStyle(stylesheet) {
		t.Fatal("container queries should use measured layout invalidation")
	}
}

func TestContainerQueryTokens(t *testing.T) {
	names := normalizeContainerName("  Card\t sidebar  ")
	if names != "card sidebar" || containerNameMatches(names, "side") {
		t.Fatalf("invalid container names %q", names)
	}
	for _, input := range []string{"16 / 0", "16 / 9 / 2", " / 9"} {
		if _, ok := parseQueryValue(input); ok {
			t.Errorf("accepted invalid ratio %q", input)
		}
	}
	if n := testing.AllocsPerRun(50, func() {
		ratio, ok := parseQueryValue("16 / 9")
		if !ok || ratio != 16.0/9 || !containerNameMatches(names, "sidebar") {
			t.Fatal("container query mismatch")
		}
	}); n != 0 {
		t.Fatalf("container query allocated %g times", n)
	}
}
