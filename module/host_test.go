package module

import (
	"testing"

	"github.com/onix-engine/onix/window"
)

func TestHostFileDialogs(t *testing.T) {
	h := &Host{}
	options := window.FileDialogOptions{}
	if _, err := h.OpenFile(options); err != window.ErrFileDialogUnavailable {
		t.Fatalf("headless dialog returned %v", err)
	}
	h.Context = new(window.Context)
	var mode window.FileDialogMode
	window.RegisterFileDialogBackend(func(owner *window.Context, options window.FileDialogOptions) ([]string, error) {
		if owner != h.Context {
			t.Fatal("dialog lost its window")
		}
		mode = options.Mode
		return []string{"a", "b"}, nil
	})
	t.Cleanup(func() { window.RegisterFileDialogBackend(nil) })
	if file, err := h.OpenFile(options); err != nil || file != "a" || mode != window.FileDialogFiles {
		t.Fatalf("file %q, mode %v, error %v", file, mode, err)
	}
	if dir, err := h.OpenFolder(options); err != nil || dir != "a" || mode != window.FileDialogFolder {
		t.Fatalf("folder %q, mode %v, error %v", dir, mode, err)
	}
	if files, err := h.OpenFiles(options); err != nil || len(files) != 2 || mode != window.FileDialogMultipleFiles {
		t.Fatalf("files %v, mode %v, error %v", files, mode, err)
	}
}
