package icons

import (
	"strings"
	"testing"

	"github.com/onix-engine/onix/graphics"
)

func TestRigby2DIconSupportsTint(t *testing.T) {
	data, err := embedded.ReadFile("rigby2d.svg")
	if err != nil {
		t.Fatalf("read rigby2d icon: %v", err)
	}
	tinted := tintCurrentColor(string(data), graphics.ColorFromRGBA(10, 90, 240, 255))
	if tinted == string(data) {
		t.Fatal("rigby2d icon does not contain a tintable currentColor value")
	}
	if strings.Contains(strings.ToLower(tinted), "currentcolor") {
		t.Fatal("rigby2d icon still contains currentColor after tinting")
	}
}

func TestComponentIconSupportsTint(t *testing.T) {
	data, err := embedded.ReadFile("component.svg")
	if err != nil {
		t.Fatalf("read component icon: %v", err)
	}
	tinted := tintCurrentColor(string(data), graphics.ColorFromRGBA(10, 90, 240, 255))
	if tinted == string(data) {
		t.Fatal("component icon does not contain a tintable currentColor value")
	}
	if strings.Contains(strings.ToLower(tinted), "currentcolor") {
		t.Fatal("component icon still contains currentColor after tinting")
	}
}
