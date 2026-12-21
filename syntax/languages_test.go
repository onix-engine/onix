package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestLanguageFilesAndFences(t *testing.T) {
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
		{path: "api/v1/user.proto", language: "proto", fence: "protobuf", source: `syntax = "proto3";
package api.v1;
import public 'user/types.proto';
option (api.custom).enabled = false;
enum State { UNKNOWN = 0; }
message User {
  repeated bytes data = 1 [deprecated = true];
  map<string, api.Role> roles = 2;
  optional string /* 中文
  */ message = 3;
  oneof contact { string email = 4; }
}
service Users { rpc List(User) returns (stream User); } // RPC`, want: []wantToken{
			{"syntax", "keyword", "source.proto"}, {`"proto3"`, "string", "source.proto"}, {"v1", "module", "source.proto"},
			{"public", "keyword", "source.proto"}, {"'user/types.proto'", "string", "source.proto"}, {"State", "type", "entity.name.type.proto"},
			{"UNKNOWN", "constant", "source.proto"}, {"repeated", "keyword", "source.proto"}, {"bytes", "type", "support.type.proto"},
			{"enabled", "attribute", "source.proto"}, {"deprecated", "attribute", "source.proto"}, {"true", "constant", "source.proto"},
			{"map", "keyword", "source.proto"}, {"Role", "type", "entity.name.type.proto"},
			{"roles", "property", "source.proto"}, {"2", "number", "source.proto"}, {"/* 中文", "comment", "source.proto"},
			{"message", "property", "source.proto"}, {"oneof", "keyword", "source.proto"}, {"contact", "property", "source.proto"},
			{"Users", "type", "source.proto"}, {"List", "function", "source.proto"}, {"stream", "keyword", "source.proto"},
			{"// RPC", "comment", "source.proto"},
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
		{path: "pyproject.toml", language: "toml", fence: "toml", source: `[[tool.items]]
max-size = -1_024
"label" = """first
# still a string"""
matrix = [
 [1, 2],
]
options = { active = true, path = 'C:\' } # end`, want: []wantToken{
			{"tool.items", "module", "source.toml"}, {"max-size", "property", "source.toml"}, {"-1_024", "number", "source.toml"},
			{`"label"`, "property", "source.toml"}, {`# still a string"""`, "string", "source.toml"}, {"2", "number", "source.toml"},
			{"active", "property", "source.toml"}, {"true", "constant", "source.toml"}, {"# end", "comment", "source.toml"},
		}},
		{path: ".editorconfig", language: "ini", fence: "ini", source: "[*.{go,py}]\nindent_size = 4 ; spaces\ntrim_trailing_whitespace = true", want: []wantToken{
			{"*.{go,py}", "module", "source.ini"}, {"indent_size", "property", "source.ini"}, {"4", "number", "source.ini"},
			{"; spaces", "comment", "source.ini"}, {"true", "constant", "source.ini"},
		}},
		{path: "gradle.properties", language: "properties", fence: "properties", source: `! build
org.gradle.jvmargs=-Xmx2g
escaped\ key: line\
  #part2`, want: []wantToken{
			{"! build", "comment", "source.java-properties"}, {"org.gradle.jvmargs", "property", "source.java-properties"},
			{`escaped\ key`, "property", "source.java-properties"}, {"#part2", "string", "source.java-properties"},
		}},
		{path: ".env.production.local", language: "dotenv", fence: "env", source: `export TOKEN="a#b" # note
PORT=8080
URL=http://localhost:${PORT}`, want: []wantToken{
			{"export", "keyword", "source.dotenv"}, {"TOKEN", "property", "source.dotenv"}, {`"a#b"`, "string", "source.dotenv"},
			{"# note", "comment", "source.dotenv"}, {"8080", "number", "source.dotenv"}, {"${PORT}", "variable", "source.dotenv"},
		}},
		{path: "app.json5", language: "json5", fence: "json5", source: `{debug: true, 'size': 0xff, limit: Infinity} // note`, want: []wantToken{
			{"debug", "property", "source.json5"}, {"'size'", "property", "source.json5"}, {"0xff", "number", "source.json5"},
			{"Infinity", "number", "source.json5"}, {"// note", "comment", "source.json5"},
		}},
		{path: "items.csv", language: "csv", fence: "csv", source: `"a,""b""",,"first
second",12`, want: []wantToken{
			{`"a,""b"""`, "string", "text.csv"}, {`second"`, "string", "text.csv"}, {"12", "number", "text.csv"},
		}},
		{path: "items.tsv", language: "tsv", fence: "tsv", source: "中文,🙂\t-4.5", want: []wantToken{
			{"中文,🙂", "string", "text.tsv"}, {"-4.5", "number", "text.tsv"},
		}},
		{path: "main.tf", language: "hcl", fence: "terraform", source: `resource "example" "demo" {
  file-content = <<-END
  # text
  END
  count = 2 // copies
}`, want: []wantToken{
			{"resource", "keyword", "source.hcl"}, {"file-content", "property", "source.hcl"}, {"  # text", "string", "source.hcl"},
			{"count", "property", "source.hcl"}, {"2", "number", "source.hcl"}, {"// copies", "comment", "source.hcl"},
		}},
		{path: ".gitignore", language: "gitignore", fence: "dockerignore", source: "# skip\n!src/**/file?.go\n\\#literal", want: []wantToken{
			{"# skip", "comment", "source.ignore"}, {"!", "operator", "source.ignore"}, {"**", "operator", "source.ignore"},
			{"?", "operator", "source.ignore"}, {`\#literal`, "string", "source.ignore"},
		}},
		{path: "Dockerfile.dev", language: "dockerfile", fence: "dockerfile", source: "fRoM alpine AS base\n# note\nWORKDIR ${APP}\nEXPOSE 80", want: []wantToken{
			{"fRoM", "keyword", "source.dockerfile"}, {"AS", "keyword", "source.dockerfile"}, {"# note", "comment", "source.dockerfile"},
			{"${APP}", "variable", "source.dockerfile"}, {"80", "number", "source.dockerfile"},
		}},
		{path: "Makefile", language: "makefile", fence: "make", source: "include vars.mk\nCC := gcc\nmain.o: main.c\n\t$(CC) -c $<", want: []wantToken{
			{"include", "keyword", "source.makefile"}, {"CC", "property", "source.makefile"}, {":=", "operator", "source.makefile"},
			{"main.o", "function", "source.makefile"}, {"$(CC)", "variable", "source.makefile"}, {"$<", "variable", "source.makefile"},
		}},
		{path: "go.work", language: "gowork", fence: "gowork", source: "go 1.27\nuse (\n ./app\n)", want: []wantToken{
			{"use", "keyword", "source.go.work"}, {"./app", "module", "source.go.work"},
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
