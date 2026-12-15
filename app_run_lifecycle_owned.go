//go:build !android && !openharmony && !ios

package onix

func appRunOwnsLifecycle() bool { return true }
