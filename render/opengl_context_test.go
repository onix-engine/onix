//go:build cgo && (onix_opengl || (linux && !android && !openharmony && !onix_vulkan)) && !android && !ios && !onix_drm && (windows || linux || darwin)

package render

import (
	"strings"
	"testing"
)

func BenchmarkDesktopShaderSource(b *testing.B) {
	source := "#version 300 es\nprecision highp float;\n" + strings.Repeat("uniform highp float timer;\n", 10)
	want := "#version 330 core\n\n" + strings.Repeat("uniform float timer;\n", 10)
	if got := platformGLShaderSource(source); got != want {
		b.Fatalf("shader: %q", got)
	}
	b.ReportAllocs()
	for b.Loop() {
		platformGLShaderSource(source)
	}
}
