//go:build darwin && cgo && !ios && !onix_drm

package systray

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMacOSSubmenuLifetime(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "macos_menu_test")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "xcrun", "clang", "-Werror", "tests/macos_menu_test.m",
		"-framework", "AppKit", "-o", binary).CombinedOutput(); err != nil {
		t.Fatalf("compile macOS tray test: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(ctx, binary).CombinedOutput(); err != nil {
		t.Fatalf("macOS tray test: %v\n%s", err, out)
	}
}
