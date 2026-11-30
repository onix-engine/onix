package project

import (
	"encoding/json"
	"testing"
)

func TestAnimationComponentRejectsResourceField(t *testing.T) {
	var component AnimationComponentSpec
	if err := json.Unmarshal([]byte(`{"resource":"legacy"}`), &component); err == nil {
		t.Fatal("named animation resource fields should not decode")
	}
}
