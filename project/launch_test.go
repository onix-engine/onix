package project

import "testing"

func TestLaunchSettings(t *testing.T) {
	spec := ProjectSpec{ClearColor: "#ffffff"}
	c, enabled := spec.LaunchSettings()
	if !enabled || c.Background != spec.ClearColor || c.Progress.Style != "spinner" || c.IndicatorDelay() != 0 || c.Progress.Color == "#ffffff" {
		t.Fatalf("missing immediate, visible feedback with no artwork: %+v", c)
	}
	spec.Window.Icon = "icon.png"
	c, _ = spec.LaunchSettings()
	if c.Logo != spec.Window.Icon || c.IndicatorDelay() != 500 || c.LogoScale != .24 || c.Fit != "cover" {
		t.Fatalf("unexpected logo defaults: %+v", c)
	}
	spec.Launch = &LaunchConfig{Enabled: new(false), Logo: "custom.svg", Progress: LaunchProgress{Delay: new(0)}}
	c, enabled = spec.LaunchSettings()
	if enabled || c.Logo != "custom.svg" || c.IndicatorDelay() != 0 || spec.Launch.Progress.Style != "" {
		t.Fatal("explicit settings were overridden or mutated")
	}
}
