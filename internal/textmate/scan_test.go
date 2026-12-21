package textmate

import (
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMultilineEmbeddedScopes(t *testing.T) {
	tests := []struct {
		language, source, needle, capture, root string
	}{
		{"md", "~~~~go\n/* first\nstill comment\n*/\n~~~\nfunc F(){}\n~~~~\nafter", "F", "function", "source.go"},
		{"md", "```unknown\nvar a = 1\n```", "var", "string", "text.html.markdown"},
		{"html", "<script type=\n'example'>\nconst r = /[()]/g;\n</SCRIPT><p>done</p>", "/[()]/g", "string.regexp", "source.js"},
		{"html", "<style>\np { color: red }\n</style>", "color", "property", "source.css"},
		{"js", "const t = `outer ${`inner ${call()} tail`}\nouter tail`;", "outer tail", "string", "source.js"},
		{"rs", "/* outer /* inner */\nstill blocked */ let x = 1", "still blocked", "comment", "source.rust"},
		{"py", "s = '''start\n🙂and end'''", "🙂and end", "string", "source.python"},
		{"sh", "cat <<-'END'\n\t🙂body\n\tEND\nreturn", "return", "keyword", "source.shell"},
		{"vimdoc", "See |help-topic| and *help-tag*", "|help-topic|", "markup.link", "text.vim-help"},
		{"sql", "sElEcT 'O''Reilly', NULL FROM items", "sElEcT", "keyword", "source.sql"},
		{"sql", "SELECT 'O''Reilly' FROM items", "O''Reilly", "string", "source.sql"},
		{"sql", "SELECT \"Name\" FROM items", "\"Name\"", "property", "source.sql"},
		{"ps1", "<# first\nsecond #> Get-Item $path", "second", "comment", "source.powershell"},
		{"ps1", "IF ($TRUE) { Get-Item $path }", "Get-Item", "function", "source.powershell"},
		{"lua", "--[==[ ignored ]=]\nstill ignored ]==] local s = [[value]]", "still ignored", "comment", "source.lua"},
		{"lua", "local s = [=[open\nvalue]=]", "value", "string", "source.lua"},
	}
	for _, tc := range tests {
		t.Run(tc.language+"/"+tc.needle, func(t *testing.T) {
			g := Select(tc.language, nil)
			var state State
			var spans []Span
			offset := strings.Index(tc.source, tc.needle)
			found := false
			base := 0
			for line := range strings.SplitSeq(tc.source, "\n") {
				state, spans = g.Line(line, state, spans[:0])
				end := 0
				for _, span := range spans {
					if span.Start != end || span.End <= end || span.End > len(line) || !utf8.ValidString(line[span.Start:span.End]) {
						t.Fatalf("invalid span %+v after byte %d in %q", span, end, line)
					}
					end = span.End
					if base+span.Start <= offset && offset+len(tc.needle) <= base+span.End {
						found = span.Scope.Capture() == tc.capture && span.Scope.lang.root == tc.root
					}
				}
				if end != len(line) {
					t.Fatalf("consumed %d bytes of %q", end, line)
				}
				base += len(line) + 1
			}
			if !found {
				t.Fatalf("missing %s %s at %q", tc.root, tc.capture, tc.needle)
			}
		})
	}
}

// Exercise delimiters alongside Unicode, including malformed and partial edits.
func FuzzLineRanges(f *testing.F) {
	for _, source := range []string{"<A<B<C>> a={x => <p>{x}</p>}/>", "<?php echo '?>'; # comment ?><i>", "<x @click=\"run()\">{{format({a: 2})}}</x>", "require (\nexample.org/lib v1.2.3\n)", strings.Repeat("<i>", 30) + strings.Repeat("</i>", 30)} {
		f.Add(source)
	}
	for _, source := range []string{"/*中*/🙂", "<script>let r=/[}]/;</script>", "```go\nvar s = \"中\"\n```", "<x a\n=b🙂>!", "`abc${`x${y}`}`", "cat <<-END\n\tbody\n\tEND"} {
		f.Add(source)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 4096 || !utf8.ValidString(source) {
			return
		}
		for _, language := range []string{
			"go", "html", "md", "js", "sh", "vimdoc", "tsx", "vue", "php", "gomod", "lua", "sql", "ps1", "proto",
			"toml", "ini", "properties", "dotenv", "json5", "csv", "tsv", "hcl", "gitignore", "dockerfile", "makefile", "gowork",
		} {
			g := Select(language, nil)
			var state State
			var spans []Span
			for line := range strings.SplitSeq(source, "\n") {
				state, spans = g.Line(line, state, spans[:0])
				end := 0
				for _, span := range spans {
					if span.Start != end || span.End <= end || span.End > len(line) || !utf8.ValidString(line[span.Start:span.End]) {
						t.Fatalf("%s split or skipped bytes after %d in %q: %+v", language, end, line, span)
					}
					end = span.End
				}
				if end != len(line) {
					t.Fatalf("%s missed bytes in %q", language, line)
				}
			}
		}
	})
}

func TestCommonLanguageLookup(t *testing.T) {
	for _, tc := range []struct{ file, id, word string }{
		{"API.PROTO", "proto", "edition"}, {"proto2", "proto", "required"}, {"proto3", "proto", "oneof"},
		{"Main.java", "java", "record"}, {"app.kts", "kotlin", "fun"}, {"build.gradle", "groovy", "def"},
		{"App.swift", "swift", "struct"}, {"View.m", "objective-c", "implementation"}, {"main.dart", "dart", "extends"},
		{"Gemfile", "ruby", "def"}, {"draw.vert", "glsl", "uniform"}, {"draw.hlsli", "hlsl", "cbuffer"}, {"draw.wgsl", "wgsl", "fn"},
	} {
		g := Select(tc.file, nil)
		if g == nil || g.ID() != tc.id || g.lookupWord(tc.word) != keyword {
			t.Errorf("missing %s keyword %s for %s", tc.id, tc.word, tc.file)
		}
	}
}

func TestConfigAliases(t *testing.T) {
	for _, tc := range []struct{ name, id string }{
		{"app/.env", "dotenv"}, {".env.test.local", "dotenv"}, {"config.env", "dotenv"},
		{"Dockerfile", "dockerfile"}, {"Dockerfile.dev.dockerignore", "gitignore"}, {"Containerfile.release", "dockerfile"}, {"dev.Dockerfile", "dockerfile"},
		{"Makefile.local", "makefile"}, {"rules.mk", "makefile"}, {"GNUmakefile", "makefile"},
		{"events.jsonl", "json"}, {"logs.ndjson", "json"}, {"map.geojson", "json"}, {"tsconfig.json", "jsonc"},
		{"Cargo.lock", "toml"}, {"Pipfile", "toml"}, {".gitconfig", "ini"}, {".npmrc", "ini"},
		{".dockerignore", "gitignore"}, {".prettierignore", "gitignore"}, {"prod.tfvars", "hcl"},
	} {
		if g := Select(tc.name, nil); g == nil || g.id != tc.id {
			t.Errorf("%s: expected %s", tc.name, tc.id)
		}
	}
}

func TestWarmLanguageLines(t *testing.T) {
	for _, tc := range []struct{ language, line string }{
		{"vue", "<b :title='label'>{{format(count)}}</b>"},
		{"php", "<a title='<?= $name ?>'>text</a>"},
		{"tsx", "const items = <ul>{list.map(i => <li key={i}>{i}</li>)}</ul>"},
		{"gomod", "require example.org/lib v1.2.3 // indirect"},
		{"proto", "message Item { map<string, api.Value> values = 1; }"},
		{"toml", "app.name = '中文' # title"},
		{"ini", "enabled = yes ; comment"},
		{"properties", "org.gradle.jvmargs=-Xmx2g"},
		{"env", "export HOST='localhost'"},
		{"json5", "{key: 'value'}"},
		{"csv", `"one,two",3,"four"`},
		{"tsv", "name\t42"},
		{"hcl", "resource \"example\" \"test\" {"},
		{"gitignore", "!src/**/main.*"},
		{"dockerfile", "FROM alpine:3.20"},
		{"makefile", "app.o: main.c"},
		{"gowork", "use ./app"},
	} {
		g := Select(tc.language, nil)
		// Keep embedded grammars warm during the allocation measurement.
		js, html := Select("js", nil), Select("html", nil)
		var spans []Span
		allocs := testing.AllocsPerRun(100, func() {
			_, spans = g.Line(tc.line, State{}, spans[:0])
		})
		runtime.KeepAlive(js)
		runtime.KeepAlive(html)
		if allocs != 0 {
			t.Errorf("%s: %g allocations per warm line", tc.language, allocs)
		}
	}
}
