//go:build (!linux || android || openharmony || !cgo) && !windows

package font

func platformSystemFontFiles() []string { return nil }
