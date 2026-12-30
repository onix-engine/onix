package project

// LaunchConfig describes the cover displayed while the entry scene loads.
// Image paths are relative to resources/ and are bundled separately at build time.
type LaunchConfig struct {
	Enabled         *bool          `json:"enabled,omitempty"`
	Background      string         `json:"background,omitempty"`
	BackgroundImage string         `json:"backgroundImage,omitempty"`
	Logo            string         `json:"logo,omitempty"`
	Fit             string         `json:"fit,omitempty"`
	Progress        LaunchProgress `json:"progress,omitzero"`
	LogoScale       float32        `json:"logoScale,omitempty"`
}

type LaunchProgress struct {
	Delay      *int   `json:"delay,omitempty"`
	Style      string `json:"style,omitempty"`
	Color      string `json:"color,omitempty"`
	TrackColor string `json:"trackColor,omitempty"`
}

// LaunchSettings resolves the same defaults for the host and the game.
func (s *ProjectSpec) LaunchSettings() (LaunchConfig, bool) {
	var c LaunchConfig
	if s.Launch != nil {
		c = *s.Launch
	}
	if c.Background == "" {
		c.Background = s.ClearColor
	}
	if c.Background == "" {
		c.Background = "#202531"
	}
	if c.Logo == "" {
		c.Logo = s.Window.Icon
	}
	if c.LogoScale == 0 {
		c.LogoScale = 0.24
	}
	if c.Fit == "" {
		c.Fit = "cover"
	}
	if c.Progress.Style == "" {
		c.Progress.Style = "spinner"
	}
	if c.Progress.Color == "" {
		bg, _ := ParseColor(c.Background, 1)
		c.Progress.Color = "#ffffff"
		if bg.R*.21+bg.G*.72+bg.B*.07 > .55 {
			c.Progress.Color = "#151820"
		}
	}
	if c.Progress.TrackColor == "" {
		c.Progress.TrackColor = c.Progress.Color
	}
	return c, c.Enabled == nil || *c.Enabled
}

// IndicatorDelay is in milliseconds. Without artwork, give immediate feedback.
func (c *LaunchConfig) IndicatorDelay() int {
	if c.Progress.Delay != nil {
		return *c.Progress.Delay
	}
	if c.Logo == "" && c.BackgroundImage == "" {
		return 0
	}
	return 500
}
