package compiler

import (
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/onix-engine/onix/project"
)

func validateLaunch(c *project.LaunchConfig, source fs.FS) error {
	if c == nil {
		return nil
	}
	if c.LogoScale < 0 || c.LogoScale > 1 {
		return fmt.Errorf("logoScale must be between 0 and 1")
	}
	switch c.Fit {
	case "", "cover", "contain", "stretch":
	default:
		return fmt.Errorf("unsupported fit %q", c.Fit)
	}
	switch c.Progress.Style {
	case "", "none", "spinner", "bar":
	default:
		return fmt.Errorf("unsupported progress style %q", c.Progress.Style)
	}
	if c.Progress.Delay != nil && (*c.Progress.Delay < 0 || *c.Progress.Delay > 2147483647) {
		return fmt.Errorf("progress.delay must be between 0 and 2147483647 milliseconds")
	}
	for _, color := range [...]string{c.Background, c.Progress.Color, c.Progress.TrackColor} {
		if color != "" {
			if _, err := project.ParseColor(color, 1); err != nil {
				return err
			}
		}
	}
	for _, name := range [...]string{c.Logo, c.BackgroundImage} {
		if name == "" {
			continue
		}
		normalized, err := project.NormalizeLocalResourcePath(name)
		if err != nil || name != normalized || strings.ContainsAny(name, "*?[]:\r\n") {
			return fmt.Errorf("invalid image path %q", name)
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".webp", ".svg":
		default:
			return fmt.Errorf("launch image %q must be PNG, WebP or SVG", name)
		}
		if source != nil {
			info, err := fs.Stat(source, path.Join("resources", name))
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("expected a file for %q", name)
			}
		}
	}
	return nil
}
