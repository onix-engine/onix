package font

import (
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/parse"
)

// Android's familyset files contain family and font elements with quoted
// attributes. Only direct text inside a font names its file, even when the
// font also has nested variable-axis elements.
func androidFontReference(reader io.Reader, directories []string) (systemFontReference, bool) {
	var source strings.Builder
	if _, err := io.Copy(&source, reader); err != nil {
		return systemFontReference{}, false
	}
	tokens := parse.NewTokenizer(source.String())
	var best systemFontReference
	bestScore := int(^uint(0) >> 1)
	familyCount, familyRank := 0, -1
	for {
		token, err := tokens.Next()
		if err != nil || token.Type == parse.TokenError {
			return systemFontReference{}, false
		}
		switch token.Type {
		case parse.TokenEOF:
			return best, best.path != ""
		case parse.TokenEndTag:
			if token.Data == "family" {
				familyRank = -1
			}
		case parse.TokenStartTag:
			switch token.Data {
			case "family":
				familyRank = -1
				if token.AttrValue("name") == "sans-serif" {
					familyRank = 0
				} else if familyCount == 0 {
					familyRank = 1
				}
				familyCount++
			case "font":
				if familyRank < 0 || token.AttrValue("style") == "italic" {
					continue
				}
				weight, ok := androidFontNumber(token.AttrValue("weight"))
				if !ok || weight > 1000 {
					continue
				}
				index, ok := androidFontNumber(token.AttrValue("index"))
				if !ok {
					continue
				}
				if weight == 0 {
					weight = 400
				}
				score := familyRank*1000 + max(weight-400, 400-weight)
				if score >= bestScore {
					continue
				}
				name := androidFontFilename(tokens)
				if !isSupportedFontPath(name) {
					continue
				}
				path := ""
				if filepath.IsAbs(name) {
					if fileExists(name) {
						path = strings.Clone(name)
					}
				} else {
					for _, directory := range directories {
						candidate := filepath.Join(directory, name)
						if fileExists(candidate) {
							path = candidate
							break
						}
					}
				}
				if path == "" {
					continue
				}
				best, bestScore = systemFontReference{path: path, index: index}, score
				if score == 0 {
					return best, true
				}
			}
		}
	}
}

func androidFontNumber(value string) (int, bool) {
	if value == "" {
		return 0, true
	}
	number, err := strconv.Atoi(strings.TrimSpace(value))
	return number, err == nil && number >= 0
}

func androidFontFilename(tokens *parse.Tokenizer) string {
	var name string
	depth := 0
	for {
		token, err := tokens.Next()
		if err != nil {
			return ""
		}
		switch token.Type {
		case parse.TokenText:
			if depth == 0 {
				name += token.Data
			}
		case parse.TokenStartTag:
			depth++
		case parse.TokenSelfClosingTag:
			continue
		case parse.TokenEndTag:
			if depth != 0 {
				depth--
				continue
			}
			if token.Data == "font" {
				return strings.TrimSpace(name)
			}
			return ""
		default:
			return ""
		}
	}
}
