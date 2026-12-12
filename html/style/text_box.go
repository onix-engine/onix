package style

import (
	"github.com/onix-engine/onix/internal/errutil"
	"strings"
)

func parseTextBoxEdge(raw string) (Value, error) {
	parts := strings.Fields(strings.ToLower(raw))
	if len(parts) == 1 && (parts[0] == "auto" || parts[0] == "text") {
		return Keyword(parts[0]), nil
	}
	if len(parts) != 2 {
		return Value{}, errutil.Quoted("invalid text-box-edge ", raw)
	}
	switch parts[0] {
	case "text", "cap", "ex":
	default:
		return Value{}, errutil.Quoted("unsupported text-box-edge ", raw)
	}
	under := parts[1]
	if under != "text" && under != "alphabetic" {
		return Value{}, errutil.Quoted("unsupported text-box-edge ", raw)
	}
	return Keyword(parts[0] + " " + under), nil
}
