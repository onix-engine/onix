package syntax

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"weak"
)

func TestMarkdownFenceScopesAfterEdits(t *testing.T) {
	var doc Document
	defer doc.Close()
	const goBlock = "# Title\n\n```go\npackage main\n```\n"
	const pythonBlock = "~~~python\ndef f(): pass\n~~~\n"
	for _, source := range []string{goBlock, goBlock + pythonBlock, pythonBlock} {
		if err := doc.Update("README.md", source); err != nil {
			t.Fatal(err)
		}
		for _, fixture := range []struct{ word, scope string }{
			{"package", "source.go"}, {"def", "source.python"},
		} {
			offset := strings.Index(source, fixture.word)
			if offset < 0 {
				continue
			}
			if !slices.ContainsFunc(doc.Captures(), func(c Capture) bool {
				return int(c.StartByte) == offset && c.Capture == "keyword" && strings.HasPrefix(c.Scopes, "text.html.markdown "+fixture.scope+" ")
			}) {
				t.Fatalf("missing embedded scope for %q in %q", fixture.word, source)
			}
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
	compiled := weak.Make(first.grammar)
	first.Close()
	runtime.GC()
	if compiled.Value() != second.grammar {
		t.Fatal("active document lost its compiled grammar")
	}
	second.Close()
	runtime.GC()
	if compiled.Value() != nil {
		t.Fatal("closed documents retained the grammar")
	}
}
