package node

import "testing"

func TestTextContentOwnership(t *testing.T) {
	root := NewElement("div")
	root.AppendChild(NewText(""))
	root.AppendChild(NewElement("img"))
	wrapper := NewElement("span")
	root.AppendChild(wrapper)
	text := NewText(" 中文\tGo ")
	wrapper.AppendChild(text)
	wrapper.AppendChild(NewText(""))
	if (*Node)(nil).TextContent() != "" || root.TextContent() != text.Data {
		t.Fatal("lost nested text or whitespace")
	}
	first := root.TextContent()
	text.Data = "updated"
	if first != " 中文\tGo " || root.TextContent() != "updated" {
		t.Fatal("text was stale after mutation")
	}
	second := NewText("尾")
	root.AppendChild(second)
	joined := root.TextContent()
	if joined != "updated尾" {
		t.Fatalf("concatenated text = %q", joined)
	}
	second.Data = "!"
	if joined != "updated尾" || root.TextContent() != "updated!" {
		t.Fatal("concatenated text does not own its storage")
	}
	root.Children = nil
	if root.TextContent() != "" {
		t.Fatal("retained removed descendants")
	}
}

func BenchmarkTextContent(b *testing.B) {
	root := NewElement("div")
	root.AppendChild(NewElement("img"))
	wrapper := NewElement("span")
	root.AppendChild(wrapper)
	wrapper.AppendChild(NewText("nested label"))
	wrapper.AppendChild(NewText(""))
	b.ReportAllocs()
	for b.Loop() {
		if root.TextContent() != "nested label" {
			b.Fatal("lost label")
		}
	}
}

func TestTextContentSingleValueAllocations(t *testing.T) {
	root := NewElement("div")
	wrapper := NewElement("span")
	root.AppendChild(wrapper)
	wrapper.AppendChild(NewText("nested label"))
	root.AppendChild(NewText(""))
	if allocs := testing.AllocsPerRun(100, func() {
		if root.TextContent() != "nested label" {
			panic("lost label")
		}
	}); allocs != 0 {
		t.Fatalf("nested single text allocated %g times", allocs)
	}
}

func TestNodeStringEscaping(t *testing.T) {
	doc := NewDocument()
	p := NewElement("p")
	p.SetAttr("title", "a\"b")
	p.SetAttr("id", "foo")
	p.AppendChild(NewText("a\nb\\c"))
	p.AppendChild(NewText("界"))
	doc.AppendChild(p)
	want := "#document\n  <p id=\"foo\" title=\"a\\\"b\">\n    \"a\\nb\\\\c\"\n    \"界\""
	if got := doc.String(); got != want {
		t.Fatalf("node dump = %q, want %q", got, want)
	}
}
