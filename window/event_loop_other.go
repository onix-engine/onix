//go:build cgo && (windows || (linux && !android && !openharmony && !onix_drm))

package window

func (l *EventLoop) runFrameBatch() error { return l.dispatchFrames() }
