package style

import (
	"strings"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/internal/errutil"
)

func parseTextBoxEdge(raw string) (Value, error) {
	var parts [2]string
	n, ok := cssValuesInto(raw, css.Whitespace, parts[:])
	if !ok || n == 0 {
		return Value{}, errutil.Quoted("invalid text-box-edge ", raw)
	}
	for _, keyword := range [...]string{
		"auto", "text", "text text", "text alphabetic",
		"cap text", "cap alphabetic", "ex text", "ex alphabetic",
	} {
		over, under, _ := strings.Cut(keyword, " ")
		if strings.EqualFold(parts[0], over) && strings.EqualFold(parts[1], under) {
			return Keyword(keyword), nil
		}
	}
	return Value{}, errutil.Quoted("unsupported text-box-edge ", raw)
}
