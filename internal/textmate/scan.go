package textmate

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// State contains only context that can affect the next line. Its zero value
// starts a document. It can be compared directly for incremental highlighting.
type State struct {
	fenced, embedded                                     *Grammar
	contexts                                             jsContexts
	fence, end, phpEnd                                   string
	commentDepth, luaWidth                               int
	arrayDepth                                           uint32
	luaKind                                              kind
	continuedComment                                     kind
	mode                                                 jsMode
	attr                                                 htmlAttribute
	htmlQuote                                            byte
	php                                                  phpMode
	proto                                                protoContext
	inTag, attrValue, vueExpression, continued           bool
	phpComment, phpHeredoc, modBlock, stripTabs, heredoc bool
}

func (s *State) Equal(other *State) bool {
	return s == other || s != nil && other != nil && *s == *other
}

type Span struct {
	Scope      Scope
	Start, End int
}

type scanner struct {
	g       *Grammar
	spans   *[]Span
	text    string
	base    int
	partial bool // input ends at an embedded PHP tag before the physical newline
}

func (s scanner) section(g *Grammar, start, end int) scanner {
	return scanner{g: g, spans: s.spans, text: s.text[start:end], base: s.base + start, partial: s.partial && end == len(s.text)}
}

func (s scanner) token(start, end int, k kind) {
	if end > start {
		*s.spans = append(*s.spans, Span{Scope: Scope{s.g.language, k}, Start: s.base + start, End: s.base + end})
	}
}

// Line appends nonoverlapping UTF-8 byte ranges relative to the line.
func (g *Grammar) Line(text string, state State, spans []Span) (State, []Span) {
	s := scanner{g: g, text: text, spans: &spans}
	if g.id == "markdown" {
		if s.markdown(&state) {
			return state, spans
		}
		s.g = state.fenced
	}
	switch {
	case s.g.flags&markup != 0:
		s.html(&state)
	case s.g.id == "php":
		s.phpLine(&state)
	case s.g.id == "toml":
		s.toml(&state)
	case s.g.id == "ini", s.g.id == "properties", s.g.id == "dotenv":
		s.config(&state)
	case s.g.id == "csv", s.g.id == "tsv":
		s.delimited(&state)
	case s.g.id == "gitignore":
		s.ignore()
	case s.g.id == "makefile", s.g.id == "dockerfile":
		s.build(&state)
	case s.g.id == "gomod", s.g.id == "gowork":
		s.goMod(&state)
	case s.g.id == "vimdoc":
		s.vimdoc(&state)
	default:
		s.code(&state, 0)
	}
	return state, spans
}

// code returns at the end of the line or at the enclosing markup boundary.
func (s scanner) code(st *State, i int) int {
	text := s.text
	if st.heredoc && s.g.id == "php" {
		start := skipSpace(text, i)
		end := wordEnd(text, start)
		if text[start:end] != st.end {
			s.token(i, len(text), raw)
			return len(text)
		}
		s.token(i, end, raw)
		i = end
		st.end, st.heredoc = "", false
	} else if st.heredoc {
		line := strings.TrimSuffix(text, "\r")
		if s.g.id == "hcl" && st.stripTabs {
			line = strings.TrimSpace(line)
		} else if st.stripTabs {
			line = strings.TrimLeft(line, "\t")
		}
		s.token(0, len(text), raw)
		if line == st.end {
			st.end, st.heredoc, st.stripTabs = "", false, false
		}
		return len(text)
	}
	g := s.g
	blockOpen, blockClose := "/*", "*/"
	if g.id == "powershell" {
		blockOpen, blockClose = "<#", "#>"
	}
	for i < len(text) {
		start := i
		switch {
		case st.continuedComment != plain:
			s.token(i, len(text), st.continuedComment)
			if !s.partial {
				st.continuedComment = plain
			}
			return len(text)
		case st.mode != jsCode && st.mode != jsxTypes:
			i = s.jsxMarkup(i, st)
		case st.luaWidth != 0:
			k := st.luaKind
			i = s.luaBody(i, st)
			s.token(start, i, k)
		case st.commentDepth != 0:
			i = s.comment(i, st, blockOpen, blockClose)
			s.token(start, i, blockComment)
		case st.end != "":
			delimiter := st.end
			i = s.stringBody(i, st)
			s.token(start, i, s.quotedKind(delimiter, i))
		case (g.flags&cBlock != 0 || g.id == "powershell") && strings.HasPrefix(text[i:], blockOpen):
			st.commentDepth = 1
			i = s.comment(i+len(blockOpen), st, blockOpen, blockClose)
			s.token(start, i, blockComment)
		case g.id == "lua" && (text[i] == '[' || strings.HasPrefix(text[i:], "--[")) && s.luaStart(i, st):
			k := st.luaKind
			if k == blockComment {
				i += 2
			}
			i = s.luaBody(i+st.luaWidth, st)
			s.token(start, i, k)
		case g.id == "php" && strings.HasPrefix(text[i:], "?>"):
			return i
		case text[i] == '#' && (g.id == "hcl" || g.id == "php" && !strings.HasPrefix(text[i:], "#[")):
			end := s.lineCommentEnd(i)
			s.token(i, end, hashComment)
			return end
		case g.lineComment != "" && strings.HasPrefix(text[i:], g.lineComment) && (g.id != "shellscript" || i == 0 || strings.ContainsRune(" \t;(|&", rune(text[i-1]))):
			k := slashComment
			switch g.lineComment {
			case "#":
				k = hashComment
			case ";":
				k = semiComment
			case "--":
				k = dashComment
			}
			end := s.lineCommentEnd(i)
			s.token(i, end, k)
			if s.partial {
				st.continuedComment = k
			}
			return end
		case (g.id == "shellscript" || g.id == "hcl") && strings.HasPrefix(text[i:], "<<"):
			end, delim, tabs := heredocStart(text, i)
			if delim != "" {
				st.end, st.heredoc, st.stripTabs = strings.Clone(delim), true, tabs
				s.token(i, end, operator)
				s.token(end, len(text), plain)
				return len(text)
			}
			i += 2
			s.token(start, i, operator)
		case text[i] == '/' && g.flags&template != 0 && regexpPosition(text, i):
			i = regexpEnd(text, i)
			if i == start {
				i++
				s.token(start, i, operator)
			} else {
				s.token(start, i, regexpLiteral)
			}
		case g.id == "php" && strings.HasPrefix(text[i:], "<<<") && s.phpHeredocStart(i, st):
			s.token(i, len(text), raw)
			return len(text)
		case st.mode == jsxTypes && (text[i] == '<' || text[i] == '>'):
			if text[i] == '<' {
				st.contexts.push(jsxTypes)
			} else if i == 0 || text[i-1] != '=' {
				st.mode = st.contexts.pop()
			}
			i++
			s.token(start, i, punctuation)
		case text[i] == '<' && (g.id == "tsx" || g.id == "jsx") && jsxStart(text, i):
			i = s.jsxOpen(i, st)
		case st.contexts.bits != 0 && (text[i] == '{' || text[i] == '}'):
			i++
			if text[start] == '{' {
				st.contexts.push(st.mode)
			} else {
				switch st.contexts.top() {
				case vueMustache:
					if i < len(text) && text[i] == '}' {
						st.contexts.pop()
						st.vueExpression = false
						s.token(start, i+1, punctuation)
						return i + 1
					}
				case templateString:
					st.contexts.pop()
					st.end = "`"
				default:
					st.mode = st.contexts.pop()
				}
			}
			s.token(start, i, punctuation)
		case text[i] == '"' || text[i] == '\'' && g.flags&singleQuote != 0 || text[i] == '`' && (g.flags&(rawBacktick|template) != 0 || g.id == "php"):
			// A Rust lifetime starts with an apostrophe but has no closing quote.
			if g.id == "rust" && text[i] == '\'' && i+1 < len(text) {
				n := wordEnd(text, i+1)
				if n > i+1 && (n == len(text) || text[n] != '\'') {
					i = n
					s.token(start, i, variable)
					continue
				}
			}
			triple := text[i] == '"' && g.flags&tripleDouble != 0 || text[i] == '\'' && g.flags&tripleSingle != 0
			delimiter := quoteDelimiter(text[i:], triple)
			st.end = delimiter
			i = s.stringBody(i+len(delimiter), st)
			s.token(start, i, s.quotedKind(delimiter, i))
		case text[i] == '$' && (g.id == "makefile" || g.id == "dockerfile"):
			i = variableEnd(text, i)
			s.token(start, i, variable)
		case text[i] == '$' && (g.id == "powershell" || g.id == "php" || g.id == "ruby"):
			i = wordEnd(text, i+1)
			k := variable
			if g.id == "powershell" && (strings.EqualFold(text[start:i], "$true") || strings.EqualFold(text[start:i], "$false") || strings.EqualFold(text[start:i], "$null")) {
				k = constant
			}
			s.token(start, i, k)
		case isDigit(text[i]):
			i = numberEnd(text, i)
			s.token(start, i, number)
		case isSpace(text[i]):
			i = skipSpace(text, i)
			s.token(start, i, plain)
		default:
			if i = wordEnd(text, start); i > start {
				if g.id == "hcl" {
					for i < len(text) && text[i] == '-' {
						i = wordEnd(text, i+1)
					}
				}
				if g.id == "powershell" && i < len(text) && text[i] == '-' {
					if end := wordEnd(text, i+1); end > i+1 {
						i = end
						s.token(start, i, function)
						continue
					}
				}
				s.token(start, i, s.wordKind(start, i, st))
			} else {
				_, size := utf8.DecodeRuneInString(text[i:])
				i += size
				if g.id == "proto" {
					st.proto.separator(text[start])
				}
				k := punctuation
				if strings.ContainsRune("+-*/%=!<>|&^~", rune(text[start])) {
					k = operator
				}
				s.token(start, i, k)
			}
		}
	}
	return i
}

func (s scanner) lineCommentEnd(i int) int {
	if s.g.id == "php" {
		if end := strings.Index(s.text[i:], "?>"); end >= 0 {
			return i + end
		}
	}
	return len(s.text)
}

func (s scanner) wordKind(start, end int, st *State) kind {
	word := s.text[start:end]
	switch s.g.id {
	case "json5":
		if j := skipSpace(s.text, end); j < len(s.text) && s.text[j] == ':' {
			return property
		}
		if word == "Infinity" || word == "NaN" {
			return number
		}
	case "hcl":
		if j := skipSpace(s.text, end); j < len(s.text) && s.text[j] == '=' && (j+1 == len(s.text) || s.text[j+1] != '=' && s.text[j+1] != '>') {
			return property
		}
	case "dockerfile":
		if strings.EqualFold(word, "as") {
			return keyword
		}
		if end < len(s.text) && s.text[end] == '=' {
			return property
		}
		return variable
	case "makefile":
		return variable
	}
	k := s.g.lookupWord(word)
	if s.g.id == "proto" {
		return st.proto.word(word, k)
	}
	if k != plain {
		return k
	}
	switch word {
	case "true", "false", "null", "nil", "None", "True", "False":
		return constant
	}
	if next := skipSpace(s.text, end); next < len(s.text) {
		switch s.text[next] {
		case '(':
			return function
		case ':':
			if s.g.id == "css" || s.g.id == "yaml" {
				return property
			}
		}
	}
	return variable
}

func (g *Grammar) lookupWord(word string) kind {
	if g.flags&foldWords == 0 {
		return g.words[word]
	}
	// Configured keywords fit in this buffer. Longer words are identifiers.
	var lower [32]byte
	if len(word) > len(lower) {
		return plain
	}
	for i := 0; i < len(word); i++ {
		c := word[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lower[i] = c
	}
	return g.words[string(lower[:len(word)])]
}

// A slash can start a JavaScript regexp where an expression is expected.
func regexpPosition(text string, i int) bool {
	for i > 0 && isSpace(text[i-1]) {
		i--
	}
	if i == 0 {
		return true
	}
	if strings.ContainsRune("=(:,![{;&|?", rune(text[i-1])) {
		return true
	}
	end := i
	for i > 0 && text[i-1] >= 'a' && text[i-1] <= 'z' {
		i--
	}
	switch text[i:end] {
	case "return", "throw", "yield", "case", "typeof":
		return true
	}
	return false
}

func regexpEnd(text string, start int) int {
	inClass := false
	for i := start + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				i++
				for i < len(text) && strings.ContainsRune("dgimsuvy", rune(text[i])) {
					i++
				}
				return i
			}
		}
	}
	return start
}

func (s scanner) comment(i int, st *State, open, close string) int {
	for i < len(s.text) {
		switch {
		case strings.HasPrefix(s.text[i:], close):
			st.commentDepth--
			i += 2
			if st.commentDepth == 0 {
				return i
			}
		case s.g.flags&nestedComment != 0 && strings.HasPrefix(s.text[i:], open):
			st.commentDepth++
			i += 2
		default:
			i++
		}
	}
	return i
}

// Return a static delimiter so a saved line state cannot pin an old document.
func quoteDelimiter(text string, triple bool) string {
	switch text[0] {
	case '\'':
		if triple && strings.HasPrefix(text, "'''") {
			return "'''"
		}
		return "'"
	case '"':
		if triple && strings.HasPrefix(text, `"""`) {
			return `"""`
		}
		return "\""
	default:
		return "`"
	}
}

func (s scanner) quotedKind(delimiter string, end int) kind {
	switch s.g.id {
	case "sql":
		if delimiter == `"` {
			return property
		}
	case "json", "jsonc", "json5":
		if j := skipSpace(s.text, end); j < len(s.text) && s.text[j] == ':' {
			return property
		}
	}
	return quoted
}

func (s scanner) stringBody(i int, st *State) int {
	end := st.end
	escape := byte('\\')
	doubled := s.g.flags&doubledQuote != 0
	switch {
	case doubled, end == "`" && s.g.flags&rawBacktick != 0,
		end[0] == '\'' && (s.g.id == "toml" || s.g.id == "shellscript"),
		len(end) == 3 && s.g.id == "kotlin":
		escape = 0
	case s.g.id == "powershell":
		escape = '`'
		if end == "'" {
			escape = 0
		}
	}
	for i < len(s.text) {
		switch {
		case escape != 0 && s.text[i] == escape:
			i = min(i+2, len(s.text))
		case strings.HasPrefix(s.text[i:], end):
			if (doubled || s.g.id == "powershell") && i+1 < len(s.text) && s.text[i+1] == end[0] {
				i += 2
				continue
			}
			st.end = ""
			return i + len(end)
		case end == "`" && s.g.flags&template != 0 && strings.HasPrefix(s.text[i:], "${"):
			st.end = ""
			st.contexts.push(templateString)
			return i + 2
		default:
			i++
		}
	}
	if !s.partial && end != "`" && len(end) == 1 && s.g.flags&multilineQuote == 0 {
		st.end = ""
	}
	return i
}

func heredocStart(text string, start int) (int, string, bool) {
	i := start + 2
	tabs := i < len(text) && text[i] == '-'
	if tabs {
		i++
	}
	i = skipSpace(text, i)
	var quote byte
	if i < len(text) && (text[i] == '"' || text[i] == '\'') {
		quote = text[i]
		i++
	}
	end := wordEnd(text, i)
	if end == i || quote != 0 && (end >= len(text) || text[end] != quote) {
		return start, "", false
	}
	delim := text[i:end]
	if quote != 0 {
		end++
	}
	return end, delim, tabs
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\f' }
func skipSpace(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	return i
}

func wordEnd(s string, i int) int {
	start := i
	for i < len(s) {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > start && isDigit(c) {
			i++
			continue
		}
		if c < utf8.RuneSelf {
			break
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(r) && !(i > start && (unicode.IsDigit(r) || unicode.IsMark(r))) {
			break
		}
		i += n
	}
	return i
}

func numberEnd(s string, i int) int {
	base := byte(10)
	if s[i] == '0' && i+1 < len(s) {
		switch s[i+1] {
		case 'x', 'X':
			base = 16
		case 'b', 'B':
			base = 2
		case 'o', 'O':
			base = 8
		}
		if base != 10 {
			i += 2
		}
	}
	digits := func() {
		for i < len(s) {
			c := s[i]
			if c == '_' || c >= '0' && c <= '9' && c-'0' < base || base == 16 && (c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				i++
				continue
			}
			break
		}
	}
	digits()
	if i < len(s) && s[i] == '.' && (i+1 == len(s) || s[i+1] != '.') {
		i++
		digits()
	}
	if i < len(s) && (base == 10 && (s[i] == 'e' || s[i] == 'E') || base == 16 && (s[i] == 'p' || s[i] == 'P')) {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && isDigit(s[j]) {
			i = j
			for i < len(s) && (isDigit(s[i]) || s[i] == '_') {
				i++
			}
		}
	}
	return i
}
