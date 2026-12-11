//go:build !onix_release

package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnimationComponentRejectsResourceField(t *testing.T) {
	var component AnimationComponentSpec
	if err := json.Unmarshal([]byte(`{"resource":"legacy"}`), &component); err == nil || !strings.Contains(err.Error(), `unknown field "resource"`) {
		t.Fatalf("expected an unknown resource field error, got %v", err)
	}
}
