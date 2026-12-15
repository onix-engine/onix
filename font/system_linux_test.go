//go:build linux && !android && !openharmony && cgo

package font

import (
	"os"
	"testing"
)

func TestLinuxDefaultFontUsesFontconfigSansSerif(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if !fontconfigAvailable() {
		t.Skip("Fontconfig library unavailable")
	}
	reference, ok := platformDefaultFont()
	if !ok {
		if len(platformSystemFontFiles()) == 0 {
			t.Skip("Fontconfig has no system fonts")
		}
		t.Fatal("Fontconfig could not resolve sans-serif without external commands")
	}
	if reference.face == "" {
		t.Fatal("Fontconfig returned an empty PostScript name")
	}
	if _, err := os.Stat(reference.path); err != nil {
		t.Fatalf("Fontconfig UI font path %q: %v", reference.path, err)
	}
}
