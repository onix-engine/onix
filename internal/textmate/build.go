package textmate

import "strings"

// Ignore files treat # and ! specially only at the beginning of a pattern.
func (s scanner) ignore() {
	text := s.text
	if strings.HasPrefix(text, "#") {
		s.token(0, len(text), hashComment)
		return
	}
	start := 0
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == '\\':
			i++
		case i == 0 && text[i] == '!', text[i] == '*', text[i] == '?':
			s.token(start, i, raw)
			op := i
			if strings.HasPrefix(text[i:], "**") {
				i++
			}
			s.token(op, i+1, operator)
			start = i + 1
		}
	}
	s.token(start, len(text), raw)
}

func continuedLine(text string) bool {
	text = strings.TrimSuffix(text, "\r")
	return (len(text)-len(strings.TrimRight(text, "\\")))%2 != 0
}

func (s scanner) build(st *State) {
	text := s.text
	i := skipSpace(text, 0)
	s.token(0, i, plain)
	if i == len(text) {
		return
	}
	if text[i] == '#' {
		s.token(i, len(text), hashComment)
		return
	}
	continued := st.continued
	st.continued = continuedLine(text)
	if !continued {
		if s.g.id == "dockerfile" {
			end := wordEnd(text, i)
			if s.g.lookupWord(text[i:end]) == keyword {
				s.token(i, end, keyword)
				i = end
			}
		} else if text[0] != '\t' {
			i = s.makePrefix(i)
		}
	}
	s.code(st, i)
}

func (s scanner) makePrefix(i int) int {
	text := s.text
	end := wordEnd(text, i)
	if s.g.lookupWord(text[i:end]) == keyword && (end == len(text) || isSpace(text[end])) {
		s.token(i, end, keyword)
		return end
	}
	sep := strings.IndexAny(text[i:], ":=#")
	if sep < 0 || text[i+sep] == '#' {
		return i
	}
	sep += i
	end = sep + 1
	k := function
	if text[sep] == '=' {
		k = property
		if sep > i && strings.ContainsRune("+?!", rune(text[sep-1])) {
			sep--
		}
	} else if end < len(text) && text[end] == '=' {
		k = property
		end++
	}
	for i < sep {
		start := i
		if isSpace(text[i]) {
			i = skipSpace(text, i)
			s.token(start, i, plain)
		} else {
			for i < sep && !isSpace(text[i]) {
				i++
			}
			s.token(start, i, k)
		}
	}
	s.token(sep, end, operator)
	return end
}

func variableEnd(text string, i int) int {
	i++
	if i == len(text) {
		return i
	}
	switch text[i] {
	case '(', '{':
		close := byte(')')
		if text[i] == '{' {
			close = '}'
		}
		if n := strings.IndexByte(text[i+1:], close); n >= 0 {
			return i + n + 2
		}
		return len(text)
	case '@', '<', '^', '?', '*', '%', '$', '|', '+':
		return i + 1
	}
	return wordEnd(text, i)
}
