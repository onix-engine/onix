//go:build !windows && !darwin && (!linux || !cgo) && !android && !ios

package font

func platformDefaultFont() (systemFontReference, bool) {
	return systemFontReference{}, false
}
