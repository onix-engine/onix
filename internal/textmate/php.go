package textmate

import "strings"

type phpMode uint8

const (
	phpHTML phpMode = iota
	phpCode
	phpSnippet
)

// Start distinguishes a PHP file (initially HTML) from a fenced snippet,
// which may omit its opening tag.
func (g *Grammar) Start(name string) State {
	if g.id == "php" && (strings.EqualFold(name, g.id) || containsWord(g.aliases, strings.ToLower(name))) {
		return State{php: phpSnippet}
	}
	return State{}
}

func (s scanner) phpLine(st *State) {
	text := s.text
	if st.php == phpSnippet {
		i := skipSpace(text, 0)
		if i == len(text) {
			s.token(0, i, plain)
			return
		}
		st.php = phpCode
		if text[i] == '<' {
			st.php = phpHTML
		}
	}
	for i := 0; i < len(text); {
		if st.php == phpCode {
			// PHP can interrupt even a quoted HTML attribute. Preserve the
			// outer lexer while scanning strings and comments inside PHP.
			inner := State{end: st.phpEnd, heredoc: st.phpHeredoc}
			if st.phpComment {
				inner.commentDepth = 1
			}
			i = s.code(&inner, i)
			st.phpEnd, st.phpHeredoc, st.phpComment = inner.end, inner.heredoc, inner.commentDepth != 0
			if i == len(text) {
				return
			}
			s.token(i, i+2, punctuation)
			st.php = phpHTML
			i += 2
		} else {
			open, end := phpOpening(text, i)
			if open > i {
				html := s.section(Select("html", nil), i, open)
				html.partial = open < len(text)
				html.html(st)
			}
			if open == len(text) {
				return
			}
			s.token(open, end, punctuation)
			st.php = phpCode
			i = end
		}
	}
}

func phpOpening(text string, i int) (int, int) {
	for i < len(text) {
		next := strings.Index(text[i:], "<?")
		if next < 0 {
			break
		}
		i += next
		tail := text[i+2:]
		switch {
		case strings.HasPrefix(tail, "="):
			return i, i + 3
		case len(tail) >= 3 && strings.EqualFold(tail[:3], "php") && (len(tail) == 3 || isSpace(tail[3])):
			return i, i + 5
		}
		i += 2
	}
	return len(text), len(text)
}

// Both heredoc and nowdoc keep PHP closing tags literal until the label.
func (s scanner) phpHeredocStart(i int, st *State) bool {
	text := strings.TrimSpace(s.text[i+3:])
	if len(text) >= 2 && (text[0] == '\'' || text[0] == '"') && text[len(text)-1] == text[0] {
		text = text[1 : len(text)-1]
	}
	if text == "" || wordEnd(text, 0) != len(text) {
		return false
	}
	st.end, st.heredoc = strings.Clone(text), true
	return true
}
