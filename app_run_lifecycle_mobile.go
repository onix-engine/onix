//go:build android || ios || openharmony

package onix

func appRunOwnsLifecycle() bool { return false }
