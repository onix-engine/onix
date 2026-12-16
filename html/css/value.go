package css

import (
	"errors"
	"iter"
	"strings"
)

// StripComments preserves quoted text and separates tokens around comments.
func StripComments(input string) (string, error) {
	if !strings.Contains(input, "/*") {
		return input, nil
	}
	var builder strings.Builder
	writeStart := 0
	var quote byte
	escaped := false
	for index := 0; index < len(input); index++ {
		ch := input[index]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch != '/' || index+1 >= len(input) || input[index+1] != '*' {
			continue
		}
		if builder.Cap() == 0 {
			builder.Grow(len(input))
		}
		builder.WriteString(input[writeStart:index])
		commentEnd := strings.Index(input[index+2:], "*/")
		if commentEnd < 0 {
			return "", errors.New("unterminated CSS comment")
		}
		builder.WriteByte(' ')
		index += 2 + commentEnd + 1
		writeStart = index + 1
	}
	if builder.Cap() == 0 {
		return input, nil
	}
	builder.WriteString(input[writeStart:])
	return builder.String(), nil
}

type ValueSeparator uint8

const (
	Commas ValueSeparator = iota
	Whitespace
	WhitespaceOrSlash
)

// Values yields borrowed top-level CSS components. Comma lists preserve empty
// entries for validation. In a background shorthand the slash is its own token.
func Values(input string, separator ValueSeparator) iter.Seq[string] {
	return func(yield func(string) bool) { scanValues(input, separator, yield) }
}

// The same scanner serves all iterators. Keep separators inside strings,
// escapes and nested functions as part of the borrowed component.
func scanValues(input string, separator ValueSeparator, yield func(string) bool) {
	start, end, depth := 0, 0, 0
	var comma bool
	var quote byte
	for i := 0; i < len(input); i++ {
		c := input[i]
		if c == '\\' {
			if i+1 < len(input) {
				i++
			}
		} else if quote != 0 {
			if c == quote {
				quote = 0
			}
		} else {
			switch c {
			case '"', '\'':
				quote = c
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			case ',':
				if depth == 0 && separator == Commas {
					if !yield(input[start:end]) {
						return
					}
					comma = true
					start = i + 1
				}
			case ' ', '\t', '\r', '\n', '\f', '/':
				if depth != 0 || c == '/' && separator != WhitespaceOrSlash {
					break
				}
				if separator == Commas {
					if start == i {
						start, end = i+1, i+1
					}
					continue
				}
				if start < i && !yield(input[start:i]) {
					return
				}
				if c == '/' && !yield("/") {
					return
				}
				start = i + 1
			}
		}
		end = i + 1
	}
	if start < end || comma {
		yield(input[start:end])
	}
}
