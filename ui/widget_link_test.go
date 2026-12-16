package ui

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Build standalone programs. The test binary itself references every widget.
func TestWidgetLinking(t *testing.T) {
	if testing.Short() {
		t.Skip("requires building standalone binaries")
	}
	const main = `package main
import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/ui"
)
func main() {
	w := ecs.NewWorld()
	ui.RegisterRuntimeFeature[ui.Widgets](w)
	button := ui.SpawnButton(w, ui.ButtonOptions{})
	_ = button
	`
	const stages = `
	ui.UpdateSystem("").Run(w)
	ui.Sync(w)
	ui.SyncAfterLayout(w)
}
`
	for _, test := range []struct{ name, call, handler string }{
		{"button", "", ""},
		{"checkbox", "ui.BindControl(w, button, ui.ControlOptions{}, ui.Toggle[bool]{})", "syncCheckboxElement"},
		{"number", "ui.SpawnNumberInput(w, ui.NumberInputOptions{})", "syncNumberInputs"},
		{"progress", "ui.SpawnProgress(w, ui.ProgressOptions{})", "syncProgress"},
		{"tab", "ui.SpawnTab(w, ui.TabOptions{})", "syncTabItemSurface"},
		{"scroll", "ui.SpawnControl(w, ui.ControlOptions{}, ui.ScrollArea{})", "prepareNativeScrollAreas"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			source, binary := filepath.Join(dir, "main.go"), filepath.Join(dir, "app")
			if err := os.WriteFile(source, []byte(main+test.call+stages), 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("go", "build", "-p", "2", "-buildvcs=false", "-o", binary, source).CombinedOutput(); err != nil {
				t.Fatalf("build widget sample: %v\n%s", err, out)
			}
			symbols, err := exec.Command("go", "tool", "nm", binary).CombinedOutput()
			if err != nil {
				t.Fatalf("inspect widget sample: %v\n%s", err, symbols)
			}
			for _, name := range []string{"syncWidgets", "syncCheckboxElement", "syncProgress", "syncNumberInputs", "syncTabItemSurface", "prepareNativeScrollAreas", "syncValueText"} {
				want := name == "syncWidgets" || name == test.handler || name == "syncValueText" && test.name == "number"
				if got := bytes.Contains(symbols, []byte("github.com/onix-engine/onix/ui."+name+"\n")); got != want {
					t.Errorf("linked %s = %t, want %t", name, got, want)
				}
			}
		})
	}
}
