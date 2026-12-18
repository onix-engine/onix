package textmate

type kind uint8

const (
	plain kind = iota
	variable
	keyword
	typeName
	namedType
	function
	number
	constant
	quoted
	raw
	slashComment
	hashComment
	semiComment
	dashComment
	blockComment
	operator
	punctuation
	tag
	attribute
	property
	heading
	bold
	italic
	link
	codeSpan
	regexpLiteral
	modulePath
)

var scopes = [...]struct{ capture, name string }{
	plain:         {"text", ""},
	variable:      {"variable", "variable.other.readwrite"},
	keyword:       {"keyword", "keyword.control"},
	typeName:      {"type", "support.type"},
	namedType:     {"type", "entity.name.type"},
	function:      {"function", "entity.name.function"},
	number:        {"number", "constant.numeric"},
	constant:      {"constant", "constant.language"},
	quoted:        {"string", "string.quoted"},
	raw:           {"string", "string.quoted.other"},
	slashComment:  {"comment", "comment.line.double-slash"},
	hashComment:   {"comment", "comment.line.number-sign"},
	dashComment:   {"comment", "comment.line.double-dash"},
	semiComment:   {"comment", "comment.line.semicolon"},
	blockComment:  {"comment", "comment.block"},
	operator:      {"operator", "keyword.operator"},
	punctuation:   {"punctuation", "punctuation"},
	tag:           {"tag", "entity.name.tag"},
	attribute:     {"attribute", "entity.other.attribute-name"},
	property:      {"property", "variable.other.property"},
	heading:       {"markup.heading", "markup.heading"},
	bold:          {"markup.bold", "markup.bold"},
	italic:        {"markup.italic", "markup.italic"},
	link:          {"markup.link", "markup.underline.link"},
	codeSpan:      {"string", "markup.raw"},
	modulePath:    {"module", "entity.name.namespace"},
	regexpLiteral: {"string.regexp", "string.regexp"},
}

// Scope is a comparable palette key. A document expands a key to strings
// once, including the enclosing language for an embedded source.
type Scope struct {
	lang *language
	kind kind
}

func (g *Grammar) RootScope() Scope { return Scope{g.language, plain} }

func (s Scope) Capture() string { return scopes[s.kind].capture }
func (s Scope) Names(root string) string {
	names := s.lang.root
	if root != names {
		names = root + " " + names
	}
	if leaf := scopes[s.kind].name; leaf != "" {
		names += " " + leaf + "." + s.lang.suffix
	}
	return names
}
