package textmate

import "strings"

// Markdown fences have precedence over the embedded language's line state.
func (s scanner) markdown(st *State) bool {
	line := strings.TrimSuffix(s.text, "\r")
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i < len(line) && (line[i] == '`' || line[i] == '~') {
		end := i + 1
		for end < len(line) && line[end] == line[i] {
			end++
		}
		marker, info := line[i:end], strings.TrimSpace(line[end:])
		if len(marker) >= 3 {
			if st.fence != "" && len(marker) >= len(st.fence) && marker[0] == st.fence[0] && info == "" {
				*st = State{}
				s.token(0, len(s.text), codeSpan)
				return true
			}
			if st.fence == "" && (marker[0] != '`' || !strings.Contains(info, "`")) {
				name, _, _ := strings.Cut(info, " ")
				name, _, _ = strings.Cut(name, "\t")
				g := Select(name, nil)
				if g != nil {
					*st = g.Start(name)
				}
				st.fence, st.fenced = strings.Clone(marker), g
				s.token(0, len(s.text), codeSpan)
				return true
			}
		}
	}
	if st.fence != "" {
		if st.fenced == nil || st.fenced.id == "markdown" {
			s.token(0, len(s.text), codeSpan)
			return true
		}
		return false
	}
	if i < len(line) && line[i] == '#' {
		n := i
		for n < len(line) && line[n] == '#' {
			n++
		}
		if n-i <= 6 && (n == len(line) || isSpace(line[n])) {
			s.token(0, len(s.text), heading)
			return true
		}
	}
	for i = 0; i < len(s.text); {
		j := strings.IndexAny(s.text[i:], "*`_")
		if j < 0 {
			s.token(i, len(s.text), plain)
			break
		}
		s.token(i, i+j, plain)
		i += j
		end := i + 1
		for end < len(s.text) && s.text[end] == s.text[i] {
			end++
		}
		mark := s.text[i:end]
		close := strings.Index(s.text[end:], mark)
		if close < 0 {
			s.token(i, end, plain)
			i = end
			continue
		}
		k := italic
		if mark[0] == '`' {
			k = codeSpan
		} else if len(mark) >= 2 {
			k = bold
		}
		end += close + len(mark)
		s.token(i, end, k)
		i = end
	}
	return true
}

func tagWordEnd(text string, i int) int {
	for i < len(text) {
		next := wordEnd(text, i)
		if next > i {
			i = next
			continue
		}
		if text[i] != '-' && text[i] != ':' && text[i] != '.' && !isDigit(text[i]) {
			break
		}
		i++
	}
	return i
}

// Vim help uses *tags* and |references|, and indented examples after a trailing >.
func (s scanner) vimdoc(st *State) {
	text := strings.TrimSuffix(s.text, "\r")
	if st.end == ">" {
		if len(text) == 0 || isSpace(text[0]) {
			s.token(0, len(s.text), codeSpan)
			return
		}
		st.end = ""
	}
	if strings.HasSuffix(strings.TrimRight(text, " \t"), ">") {
		st.end = ">"
	}
	if len(text) > 0 && text[0] >= 'A' && text[0] <= 'Z' && strings.Trim(text, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 ._-") == "" {
		s.token(0, len(s.text), heading)
		return
	}
	for i := 0; i < len(s.text); {
		j := strings.IndexAny(s.text[i:], "*|")
		if j < 0 {
			s.token(i, len(s.text), plain)
			break
		}
		s.token(i, i+j, plain)
		i += j
		end := i + 1
		for end < len(s.text) && s.text[end] != s.text[i] && !isSpace(s.text[end]) {
			end++
		}
		if end > i+1 && end < len(s.text) && s.text[end] == s.text[i] {
			k := tag
			if s.text[i] == '|' {
				k = link
			}
			s.token(i, end+1, k)
			i = end + 1
		} else {
			s.token(i, i+1, plain)
			i++
		}
	}
}
