package textmate

import (
	"strings"
	"unicode/utf8"
)

type jsMode uint8

const (
	jsCode jsMode = iota
	jsxText
	jsxTag
	jsxClose
	templateString
	vueMustache
	jsxTypes
)

// Each delimiter saves the mode to resume after it closes. The first 21
// levels fit inline. Overflow blocks are immutable across saved line states.
type jsContexts struct {
	outer *jsContexts
	bits  uint64
}

func (c *jsContexts) push(mode jsMode) {
	if c.bits>>60 != 0 {
		block := *c
		c.outer, c.bits = &block, 0
	}
	c.bits = c.bits<<3 | uint64(mode+1)
}

func (c *jsContexts) top() jsMode { return jsMode(c.bits&7) - 1 }

func (c *jsContexts) pop() jsMode {
	mode := c.top()
	c.bits >>= 3
	if c.bits == 0 && c.outer != nil {
		*c = *c.outer
	}
	return mode
}

// JSX can begin in expression position. A comma, constraint or default
// following the name introduces TypeScript type parameters instead.
func jsxStart(text string, i int) bool {
	if !regexpPosition(text, i) && !strings.HasSuffix(strings.TrimRight(text[:i], " \t\r"), "=>") {
		return false
	}
	start := i + 1
	if start < len(text) && text[start] == '>' {
		return true
	}
	if wordEnd(text, start) == start {
		return false
	}
	end := skipSpace(text, tagWordEnd(text, start))
	if end == len(text) {
		return true
	}
	switch text[end] {
	case ',', '=':
		return false
	case '>':
		after := skipSpace(text, end+1)
		return after == len(text) || text[after] != '(' || !strings.Contains(text[after:], "=>")
	}
	return text[end:wordEnd(text, end)] != "extends"
}

func (s scanner) jsxOpen(i int, st *State) int {
	end := tagWordEnd(s.text, i+1)
	s.token(i, i+1, punctuation)
	s.token(i+1, end, tag)
	st.contexts.push(st.mode)
	st.mode = jsxTag
	if s.g.id == "tsx" && end < len(s.text) && s.text[end] == '<' {
		st.contexts.push(jsxTag)
		st.mode = jsxTypes
		s.token(end, end+1, punctuation)
		end++
	}
	return end
}

func (s scanner) jsxMarkup(i int, st *State) int {
	text := s.text
	switch {
	case st.end != "":
		end := strings.IndexByte(text[i:], st.end[0])
		if end < 0 {
			s.token(i, len(text), quoted)
			return len(text)
		}
		st.end = ""
		s.token(i, i+end+1, quoted)
		return i + end + 1
	case text[i] == '{':
		st.contexts.push(st.mode)
		st.mode = jsCode
		s.token(i, i+1, punctuation)
		return i + 1
	case st.mode == jsxText && strings.HasPrefix(text[i:], "</"):
		end := tagWordEnd(text, i+2)
		s.token(i, i+2, punctuation)
		s.token(i+2, end, tag)
		st.mode = jsxClose
		return end
	case text[i] == '<':
		return s.jsxOpen(i, st)
	case st.mode == jsxText:
		end := strings.IndexAny(text[i:], "<{")
		if end < 0 {
			end = len(text) - i
		}
		s.token(i, i+end, plain)
		return i + end
	case strings.HasPrefix(text[i:], "/>"):
		st.mode = st.contexts.pop()
		s.token(i, i+2, punctuation)
		return i + 2
	case text[i] == '>':
		if st.mode == jsxClose {
			st.mode = st.contexts.pop()
		} else {
			st.mode = jsxText
		}
		s.token(i, i+1, punctuation)
		return i + 1
	case text[i] == '"' || text[i] == '\'':
		end := strings.IndexByte(text[i+1:], text[i])
		if end < 0 {
			st.end = quoteDelimiter(text[i:], false)
			s.token(i, len(text), quoted)
			return len(text)
		}
		s.token(i, i+end+2, quoted)
		return i + end + 2
	case isSpace(text[i]):
		end := skipSpace(text, i)
		s.token(i, end, plain)
		return end
	default:
		end := tagWordEnd(text, i)
		if end > i {
			s.token(i, end, attribute)
			return end
		}
		_, width := utf8.DecodeRuneInString(text[i:])
		s.token(i, i+width, punctuation)
		return i + width
	}
}
