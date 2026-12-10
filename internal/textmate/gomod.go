package textmate

import "strings"

func (s scanner) goMod(st *State) {
	text := s.text
	first := true
	for i := 0; i < len(text); {
		start := i
		k := modulePath
		switch {
		case isSpace(text[i]):
			i = skipSpace(text, i)
			s.token(start, i, plain)
			continue
		case strings.HasPrefix(text[i:], "//"):
			s.token(i, len(text), slashComment)
			return
		case strings.HasPrefix(text[i:], "=>"):
			i += 2
			k = operator
		case text[i] == '"', text[i] == '`':
			st.end = quoteDelimiter(text[i:], false)
			i = s.stringBody(i+1, st)
			st.end = "" // go.mod tokens end at the newline.
			k = quoted
		case strings.ContainsRune("()[],", rune(text[i])):
			switch text[i] {
			case '(':
				st.modBlock = true
			case ')':
				st.modBlock = false
			}
			i++
			k = punctuation
		default:
			for i < len(text) && !isSpace(text[i]) && !strings.ContainsRune("()[],", rune(text[i])) && !strings.HasPrefix(text[i:], "=>") && !strings.HasPrefix(text[i:], "//") {
				i++
			}
			word := text[start:i]
			if first && !st.modBlock && s.g.words[word] == keyword {
				k = keyword
			} else if version := strings.TrimPrefix(strings.TrimPrefix(word, "go"), "v"); len(version) > 0 && isDigit(version[0]) && !strings.ContainsAny(version, "/\\") {
				k = number
			}
		}
		s.token(start, i, k)
		first = false
	}
}
