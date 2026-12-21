package textmate

import "strings"

func scalarKind(value string) kind {
	switch value {
	case "true", "false", "null", "inf", "+inf", "-inf", "nan", "+nan", "-nan":
		return constant
	}
	i := 0
	if len(value) > 0 && (value[0] == '+' || value[0] == '-') {
		i++
	}
	if i < len(value) && isDigit(value[i]) && numberEnd(value, i) == len(value) {
		return number
	}
	return raw
}

// A TOML table header is only possible outside an array or multiline string.
func (s scanner) toml(st *State) {
	text := s.text
	i := 0
	if st.end == "" {
		i = skipSpace(text, 0)
		s.token(0, i, plain)
	}
	header := st.end == "" && st.arrayDepth == 0 && i < len(text) && text[i] == '['
	for i < len(text) {
		start := i
		k := punctuation
		switch {
		case st.end != "", text[i] == '"', text[i] == '\'':
			if st.end == "" {
				st.end = quoteDelimiter(text[i:], true)
				i += len(st.end)
			}
			i = s.stringBody(i, st)
			k = quoted
		case isSpace(text[i]):
			i = skipSpace(text, i)
			s.token(start, i, plain)
			continue
		case text[i] == '#':
			s.token(i, len(text), hashComment)
			return
		case text[i] == '[':
			if !header {
				st.arrayDepth++
			}
			i++
		case text[i] == ']':
			if st.arrayDepth > 0 {
				st.arrayDepth--
			}
			i++
		case text[i] == '=':
			i++
			k = operator
		case text[i] == '{', text[i] == '}', text[i] == ',':
			i++
		default:
			for i < len(text) && !isSpace(text[i]) && !strings.ContainsRune("[]{}=,#\"'", rune(text[i])) {
				i++
			}
			k = scalarKind(text[start:i])
		}
		if k != punctuation && k != operator {
			if header {
				k = modulePath
			} else if j := skipSpace(text, i); j < len(text) && text[j] == '=' {
				k = property
			}
		}
		s.token(start, i, k)
	}
}

// INI, dotenv and Java properties share a key/value layout but differ in
// separators, comment positions and continuation rules.
func (s scanner) config(st *State) {
	text := s.text
	ini, props := s.g.id == "ini", s.g.id == "properties"
	i := skipSpace(text, 0)
	if st.end != "" {
		i = s.stringBody(0, st)
		s.token(0, i, quoted)
		s.configValue(i, st)
		return
	}
	s.token(0, i, plain)
	if st.continued {
		s.propertyValue(i, st)
		return
	}
	if i == len(text) {
		return
	}
	switch {
	case text[i] == '#', props && text[i] == '!':
		s.token(i, len(text), hashComment)
		return
	case ini && text[i] == ';':
		s.token(i, len(text), semiComment)
		return
	case ini && text[i] == '[':
		// EditorConfig section names can themselves contain glob brackets.
		if end := strings.LastIndexByte(text, ']'); end > i {
			s.token(i, i+1, punctuation)
			s.token(i+1, end, modulePath)
			s.token(end, end+1, punctuation)
			s.configValue(end+1, st)
			return
		}
	case s.g.id == "dotenv" && strings.HasPrefix(text[i:], "export") && i+6 < len(text) && isSpace(text[i+6]):
		s.token(i, i+6, keyword)
		end := skipSpace(text, i+6)
		s.token(i+6, end, plain)
		i = end
	}
	start := i
	for i < len(text) && text[i] != '=' {
		if text[i] == ':' && (ini || props) || props && isSpace(text[i]) {
			break
		}
		if props && text[i] == '\\' && i+1 < len(text) {
			i++
		}
		i++
	}
	end := start + len(strings.TrimRight(text[start:i], " \t\r"))
	s.token(start, end, property)
	i = skipSpace(text, i)
	s.token(end, i, plain)
	if i < len(text) && (text[i] == '=' || text[i] == ':') {
		s.token(i, i+1, operator)
		i++
	}
	if props {
		s.propertyValue(i, st)
	} else {
		s.configValue(i, st)
	}
}

func (s scanner) propertyValue(i int, st *State) {
	start := skipSpace(s.text, i)
	trimmed := strings.TrimRight(s.text[start:], " \t\r\f")
	s.token(i, start, plain)
	s.token(start, start+len(trimmed), scalarKind(trimmed))
	s.token(start+len(trimmed), len(s.text), plain)
	st.continued = continuedLine(s.text[i:])
}

func (s scanner) configValue(i int, st *State) {
	text := s.text
	ini := s.g.id == "ini"
	for i < len(text) {
		start := i
		switch {
		case isSpace(text[i]):
			i = skipSpace(text, i)
			s.token(start, i, plain)
		case text[i] == '#':
			s.token(i, len(text), hashComment)
			return
		case ini && text[i] == ';':
			s.token(i, len(text), semiComment)
			return
		case text[i] == '"' || text[i] == '\'':
			st.end = quoteDelimiter(text[i:], false)
			i = s.stringBody(i+1, st)
			s.token(start, i, quoted)
		case !ini && text[i] == '$':
			i = variableEnd(text, i)
			s.token(start, i, variable)
		default:
			for i < len(text) && !isSpace(text[i]) && (ini || text[i] != '#' && text[i] != '$') {
				i++
			}
			value := text[start:i]
			k := scalarKind(value)
			if ini && (strings.EqualFold(value, "yes") || strings.EqualFold(value, "no") ||
				strings.EqualFold(value, "on") || strings.EqualFold(value, "off") ||
				strings.EqualFold(value, "true") || strings.EqualFold(value, "false")) {
				k = constant
			}
			s.token(start, i, k)
		}
	}
}

func (s scanner) delimited(st *State) {
	sep := byte(',')
	if s.g.id == "tsv" {
		sep = '\t'
	}
	text := s.text
	for i := 0; i < len(text); {
		start := i
		switch {
		case st.end != "" || text[i] == '"':
			if st.end == "" {
				st.end = `"`
				i++
			}
			i = s.stringBody(i, st)
			s.token(start, i, quoted)
		case text[i] == sep:
			s.token(i, i+1, punctuation)
			i++
		default:
			for i < len(text) && text[i] != sep {
				i++
			}
			s.token(start, i, scalarKind(strings.TrimSpace(text[start:i])))
		}
	}
}
