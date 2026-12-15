//go:build !windows && !darwin && (!linux || !cgo || openharmony) && !android && !ios

package font

func platformDefaultFont() (systemFontReference, bool) {
	return systemFontReference{}, false
}
