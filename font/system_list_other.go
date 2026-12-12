//go:build (!linux || android || !cgo) && !windows

package font

func platformSystemFontFiles() []string { return nil }
