package textmate

import "strings"

// Lua long strings and comments close only at the same number of equals signs
// used by the opening bracket. Keep the width in the incremental line state.
func (s scanner) luaStart(i int, st *State) bool {
	k := raw
	if s.text[i] == '-' {
		k = blockComment
		i += 2
	}
	end := i + 1
	for end < len(s.text) && s.text[end] == '=' {
		end++
	}
	if end == len(s.text) || s.text[end] != '[' {
		return false
	}
	st.luaWidth, st.luaKind = end-i+1, k
	return true
}

func (s scanner) luaBody(i int, st *State) int {
	for i < len(s.text) {
		n := strings.IndexByte(s.text[i:], ']')
		if n < 0 {
			break
		}
		start := i + n
		i = start + 1
		for i < len(s.text) && s.text[i] == '=' {
			i++
		}
		if i < len(s.text) && s.text[i] == ']' && i-start+1 == st.luaWidth {
			st.luaWidth, st.luaKind = 0, plain
			return i + 1
		}
	}
	return len(s.text)
}
