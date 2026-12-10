package textmate

import (
	"strings"
	"unicode/utf8"
)

type htmlAttribute uint8

const (
	ordinaryAttribute htmlAttribute = iota
	scriptLanguage
	vueDirective
)

func (s scanner) html(st *State) {
	text := s.text
	vue := s.g.id == "vue"
	for i := 0; i < len(text); {
		start := i
		switch {
		case st.inTag:
			i = s.htmlAttribute(i, st)
		case st.embedded != nil:
			close := "</script"
			if st.embedded.id == "css" {
				close = "</style"
			}
			end := rawElementEnd(text, i, close)
			s.section(st.embedded, i, end).code(st, 0)
			if end == len(text) {
				return
			}
			*st = State{fence: st.fence, fenced: st.fenced}
			i = end
		case st.vueExpression:
			i = s.section(Select("js", nil), 0, len(text)).code(st, i)
		case st.end == "-->" || strings.HasPrefix(text[i:], "<!--"):
			if st.end == "" {
				st.end = "-->"
				i += 4
			}
			end := strings.Index(text[i:], "-->")
			if end < 0 {
				s.token(start, len(text), blockComment)
				return
			}
			i += end + 3
			st.end = ""
			s.token(start, i, blockComment)
		case vue && strings.HasPrefix(text[i:], "{{"):
			st.contexts.push(vueMustache)
			st.vueExpression = true
			s.token(i, i+2, punctuation)
			i += 2
		case text[i] == '<':
			i++
			closing := i < len(text) && text[i] == '/'
			if closing {
				i++
			}
			end := tagWordEnd(text, i)
			s.token(start, i, punctuation)
			if end == i {
				continue
			}
			name := text[i:end]
			st.inTag = true
			if !closing && s.g.id != "xml" {
				switch {
				case strings.EqualFold(name, "script"):
					st.embedded = Select("js", nil)
				case strings.EqualFold(name, "style"):
					st.embedded = Select("css", nil)
				}
			}
			s.token(i, end, tag)
			i = end
		default:
			for i < len(text) && text[i] != '<' && !(vue && strings.HasPrefix(text[i:], "{{")) {
				i++
			}
			s.token(start, i, plain)
		}
	}
}

func rawElementEnd(text string, i int, close string) int {
	for i < len(text) {
		next := strings.IndexByte(text[i:], '<')
		if next < 0 {
			break
		}
		i += next
		tail := text[i:]
		if len(tail) >= len(close) && strings.EqualFold(tail[:len(close)], close) {
			if len(tail) == len(close) || isSpace(tail[len(close)]) || tail[len(close)] == '>' || tail[len(close)] == '/' {
				return i
			}
		}
		i++
	}
	return len(text)
}

func (s scanner) htmlAttribute(i int, st *State) int {
	text := s.text
	start := i
	switch {
	case st.htmlQuote != 0:
		return s.attributeBody(i, i, st)
	case isSpace(text[i]):
		i = skipSpace(text, i)
		s.token(start, i, plain)
	case strings.HasPrefix(text[i:], "/>") || text[i] == '>':
		if text[i] == '/' {
			st.embedded = nil
			i++
		}
		i++
		st.inTag, st.attrValue, st.attr = false, false, ordinaryAttribute
		s.token(start, i, punctuation)
	case text[i] == '=':
		st.attrValue = true
		i++
		s.token(start, i, punctuation)
	case text[i] == '"' || text[i] == '\'':
		st.htmlQuote = text[i]
		return s.attributeBody(i, i+1, st)
	case st.attrValue:
		return s.attributeBody(i, i, st)
	default:
		// HTML attribute names include Vue's @event, :prop, #slot and
		// dynamic arguments such as v-bind:[name].prop.
		for i < len(text) && !isSpace(text[i]) && !strings.ContainsRune("=/>\"'", rune(text[i])) {
			i++
		}
		if i == start {
			_, width := utf8.DecodeRuneInString(text[i:])
			s.token(start, i+width, punctuation)
			return i + width
		}
		name := text[start:i]
		st.attr = ordinaryAttribute
		if s.g.id == "vue" {
			switch {
			case name == "lang" && st.embedded != nil && st.embedded.id != "css":
				st.attr = scriptLanguage
			case strings.HasPrefix(name, "v-") || strings.ContainsRune("@:#.", rune(name[0])):
				st.attr = vueDirective
			}
		}
		s.token(start, i, attribute)
	}
	return i
}

func (s scanner) attributeBody(start, i int, st *State) int {
	text := s.text
	end, next := len(text), len(text)
	closed := st.htmlQuote == 0
	if st.htmlQuote != 0 {
		if offset := strings.IndexByte(text[i:], st.htmlQuote); offset >= 0 {
			end, next, closed = i+offset, i+offset+1, true
		}
	} else {
		end = i
		for end < len(text) && !isSpace(text[end]) && text[end] != '>' && !strings.HasPrefix(text[end:], "/>") {
			end++
		}
		next = end
	}
	if st.attr == vueDirective {
		s.token(start, i, punctuation)
		s.section(Select("js", nil), i, end).code(st, 0)
		s.token(end, next, punctuation)
	} else {
		if st.attr == scriptLanguage {
			switch text[i:end] {
			case "ts", "typescript", "jsx", "tsx":
				st.embedded = Select(text[i:end], nil)
			}
		}
		s.token(start, next, quoted)
	}
	if closed {
		st.attr, st.attrValue, st.htmlQuote = ordinaryAttribute, false, 0
		st.end, st.commentDepth, st.contexts = "", 0, jsContexts{}
	}
	return next
}
