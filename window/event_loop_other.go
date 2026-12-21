//go:build cgo && (windows || (linux && !android && !openharmony && !onix_drm))

package window

func setReopenEnabled(bool) {}
func takeReopen() bool      { return false }

func (l *EventLoop) runFrameBatch() error { return l.dispatchFrames() }
