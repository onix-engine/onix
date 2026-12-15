package graphics

import "testing"

func TestImageExtension(t *testing.T) {
	for name, want := range map[string]string{"foo.BAR/image.PNG": ".png", "a.b/img": "", "img.svg": ".svg", "a/b/.jpg": ".jpg"} {
		if got := ImageExtension(name); got != want {
			t.Errorf("extension of %q = %q, want %q", name, got, want)
		}
	}
}
