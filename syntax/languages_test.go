package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestComponentAndModuleLanguages(t *testing.T) {
	type wantToken struct{ text, capture, scope string }
	for _, tc := range []struct {
		path, language, fence, source string
		want                          []wantToken
	}{
		{path: "src/App.vue", language: "vue", fence: "vue", source: `<template><Card @click.stop="submit(item)" :title="label">
{{ format({text: "}}",
count: 12}) }}</Card></template>
<script setup
  lang = "ts">
interface Props { label: string }
</script>
<style scoped>.card { color: red }</style>`, want: []wantToken{
			{"Card", "tag", "text.html.vue"}, {"@click.stop", "attribute", "text.html.vue"}, {"submit", "function", "source.js"},
			{":title", "attribute", "text.html.vue"}, {"format", "function", "source.js"}, {"12", "number", "source.js"},
			{"interface", "keyword", "source.ts"}, {"string", "type", "source.ts"}, {"color", "property", "source.css"},
		}},
		{path: "templates/item.php", language: "php", fence: "php", source: `<a title="before <?= $name ?> after">
<?PHP ECHO '?>'; /* ?>
still a comment */ $msg = <<<'END'
?> still a string
END;
# line comment ?><b>done</b></a>
<script>let title = "<?= $name ?> suffix"; const next = 42;</script>`, want: []wantToken{
			{"title", "attribute", "text.html.basic"}, {"$name", "variable", "source.php"}, {" after\"", "string", "text.html.basic"},
			{"ECHO", "keyword", "source.php"}, {"'?>'", "string", "source.php"}, {"still a comment */", "comment", "source.php"},
			{"?> still a string", "string", "source.php"}, {"# line comment ", "comment", "source.php"}, {"b", "tag", "text.html.basic"},
			{" suffix\"", "string", "source.js"}, {"const", "keyword", "source.js"},
		}},
		{path: "src/List.tsx", language: "tsx", fence: "typescriptreact", source: `const copy = <T,>(value: T) => value;
const id = <Key extends string>(key: Key) => key;
const less = left<right;
export const List = () => <>
<UI.Card<string> data-id="items" active={ready}>
{items.map(x => <span>{format(x)}</span>)}
</UI.Card></>;
const done = true;`, want: []wantToken{
			{"T", "variable", "source.tsx"}, {"Key", "variable", "source.tsx"}, {"right", "variable", "source.tsx"},
			{"UI.Card", "tag", "source.tsx"}, {"data-id", "attribute", "source.tsx"}, {"\"items\"", "string", "source.tsx"},
			{"active", "attribute", "source.tsx"}, {"ready", "variable", "source.tsx"}, {"span", "tag", "source.tsx"},
			{"format", "function", "source.tsx"}, {"true", "constant", "source.tsx"},
		}},
		{path: "project/go.mod", language: "gomod", fence: "go.mod", source: `module example.com/project
go 1.27.0
require (
	example.org/lib/v2 v2.0.0-20260101000000-abcdef123456 // indirect
)
replace example.org/lib/v2 => ../lib
retract [v1.0.0, v1.1.0]
ignore ./dist`, want: []wantToken{
			{"module", "keyword", "source.go.mod"}, {"1.27.0", "number", "source.go.mod"}, {"require", "keyword", "source.go.mod"},
			{"example.org/lib/v2", "module", "source.go.mod"}, {"v2.0.0-20260101000000-abcdef123456", "number", "source.go.mod"},
			{"// indirect", "comment", "source.go.mod"}, {"=>", "operator", "source.go.mod"}, {"../lib", "module", "source.go.mod"},
			{"v1.1.0", "number", "source.go.mod"}, {"ignore", "keyword", "source.go.mod"},
		}},
	} {
		for _, fenced := range []bool{false, true} {
			path, id, source := tc.path, tc.language, tc.source
			if fenced {
				path, id, source = "README.md", "markdown", "~~~"+tc.fence+"\n"+source+"\n~~~"
			}
			t.Run(tc.language+"/"+path, func(t *testing.T) {
				var doc Document
				if err := doc.Update(path, source); err != nil || doc.Language() != id {
					t.Fatalf("opening %s: language %q, err %v", path, doc.Language(), err)
				}
				for _, want := range tc.want {
					if !slices.ContainsFunc(doc.Captures(), func(c Capture) bool {
						return source[c.StartByte:c.EndByte] == want.text && c.Capture == want.capture && slices.Contains(strings.Fields(c.Scopes), want.scope)
					}) {
						t.Errorf("missing %s %s for %q", want.scope, want.capture, want.text)
					}
				}
			})
		}
	}
}

func TestPHPFileAndSnippetStart(t *testing.T) {
	for _, tc := range []struct{ path, source, capture string }{
		{"view.php", "return", "text"},
		{"php", "\nreturn $value;", "keyword"},
		{"README.md", "~~~php\nreturn $value;\n~~~", "keyword"},
	} {
		var doc Document
		if err := doc.Update(tc.path, tc.source); err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(doc.Captures(), func(c Capture) bool {
			return tc.source[c.StartByte:c.EndByte] == "return" && c.Capture == tc.capture
		}) {
			t.Fatalf("%s: unexpected captures %+v", tc.path, doc.Captures())
		}
	}
}
