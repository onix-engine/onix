package syntax

import (
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
	"time"
	"weak"

	textmate "github.com/eugenioenko/textmate-go"
	"github.com/eugenioenko/textmate-go/grammars"
)

func TestGrammarArchiveContainsCatalog(t *testing.T) {
	files, err := grammarFiles()
	if err != nil {
		t.Fatal(err)
	}
	scopes := append(grammars.Scopes(), "source.emacs.lisp")
	if len(files.File) != len(scopes) {
		t.Fatalf("packed %d scopes, want %d", len(files.File), len(scopes))
	}
	for _, scope := range scopes {
		f, err := files.Open(scope)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestMarkdownLoadsOnlyEnteredFenceGrammars(t *testing.T) {
	ReleaseGrammarCache()
	defer ReleaseGrammarCache()
	var doc Document
	defer doc.Close()
	const plain = "# Title\n\nSome **text**.\n"
	const withGo = plain + "\n```go\npackage main\n```\n"
	const withPython = withGo + "\n```python\ndef f(): pass\n```\n"
	var snapshots [][]Capture
	for i, source := range []string{plain, withGo, withPython} {
		if err := doc.Update("README.md", source); err != nil {
			t.Fatal(err)
		}
		grammarCache.rawMu.Lock()
		_, goLoaded := grammarCache.raw["source.go"]
		_, pythonLoaded := grammarCache.raw["source.python"]
		grammarCache.rawMu.Unlock()
		if goLoaded != (i >= 1) || pythonLoaded != (i >= 2) {
			t.Fatalf("after edit %d: loaded Go=%t, Python=%t", i, goLoaded, pythonLoaded)
		}
		snapshots = append(snapshots, slices.Clone(doc.Captures()))
	}

	registry := textmate.NewRegistry(textmate.RegistryOptions{LoadGrammar: loadRawGrammar})
	defer registry.Dispose()
	grammar, err := registry.LoadGrammar("text.html.markdown")
	if err != nil {
		t.Fatal(err)
	}
	reference := Document{grammar: grammar, language: "markdown"}
	for i, source := range []string{plain, withGo, withPython} {
		if err := reference.Update("README.md", source); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(snapshots[i], reference.Captures()) {
			t.Fatalf("highlighting differs from eagerly loaded grammars after edit %d", i)
		}
	}
}

func TestRecentlyClosedGrammarExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer ReleaseGrammarCache()
		var doc Document
		open := func(name string) {
			t.Helper()
			if err := doc.Update(name, "var value = 1"); err != nil {
				t.Fatal(err)
			}
		}
		open("one.go")
		first := weak.Make(doc.grammar)
		doc.CloseKeepingGrammar(time.Second)
		runtime.GC()
		open("two.go")
		if first.Value() != doc.grammar {
			t.Fatal("reopening recompiled a warm grammar")
		}
		open("other.css")
		second := weak.Make(doc.grammar)
		doc.CloseKeepingGrammar(2 * time.Second)
		runtime.GC()
		if first.Value() != nil {
			t.Fatal("second language kept the previous grammar warm")
		}
		time.Sleep(time.Second)
		runtime.GC()
		if second.Value() == nil {
			t.Fatal("replacement grammar expired early")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		runtime.GC()
		if second.Value() != nil {
			t.Fatal("idle grammar survived its grace period")
		}
	})
}

func TestGrammarCacheFollowsDocumentLifetime(t *testing.T) {
	var first, second Document
	const src = "# Title\n\n```go\npackage demo\n```\n"
	if err := first.Update("one.md", src); err != nil {
		t.Fatal(err)
	}
	if err := second.Update("two.md", src); err != nil {
		t.Fatal(err)
	}
	if first.grammar != second.grammar {
		t.Fatal("two live documents compiled the same grammar twice")
	}
	grammarCache.Lock()
	compiled := grammarCache.compiled["text.html.markdown"]
	grammarCache.Unlock()
	grammarCache.rawMu.Lock()
	raw := grammarCache.raw["text.html.markdown"]
	grammarCache.rawMu.Unlock()
	first.Close()
	runtime.GC()
	if compiled.Value() != second.grammar || raw.Value() == nil {
		t.Fatal("active document lost its compiled grammar or raw rules")
	}
	second.Close()
	runtime.GC()
	if compiled.Value() != nil || raw.Value() != nil {
		t.Fatal("closed documents retained the grammar")
	}
}
