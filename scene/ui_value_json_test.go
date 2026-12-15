//go:build !onix_release

package scene

import (
	"encoding/json"
	"testing"
)

func TestValJSONUsesUnitStrings(t *testing.T) {
	data, err := json.Marshal(Percent(25))
	if err != nil || string(data) != `"25%"` {
		t.Fatalf("marshal Val = %s, %v", data, err)
	}
	var value Val
	if err := json.Unmarshal([]byte(`"12.5vmin"`), &value); err != nil || value != VMin(12.5) {
		t.Fatalf("unmarshal Val = %+v, %v", value, err)
	}
}
