package editor

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/images/svg"
	"github.com/onix-engine/onix/images/webp"
	"github.com/onix-engine/onix/internal/launchimage"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
)

// A small logo can otherwise be the only reason a game links a PNG decoder.
// Keep the original PNG when another asset already needs it, or when the
// predecoded data would cost more than the decoder it replaces.
func (build *moduleBuild) prepareLaunchLogo(platform BuildPlatform, backend render.Backend) error {
	switch platform {
	case BuildPlatformLinux, BuildPlatformWindows:
		if strings.EqualFold(filepath.Ext(build.inputs.Spec.Window.Icon), ".png") {
			return nil // The native window still needs the PNG decoder.
		}
	case BuildPlatformMacOS, BuildPlatformWeChat:
	case BuildPlatformHarmonyOS:
		if backend != render.BackendVulkan {
			return nil
		}
	default:
		return nil
	}
	c, enabled := build.inputs.Spec.LaunchSettings()
	if !enabled || !strings.EqualFold(filepath.Ext(c.Logo), ".png") ||
		strings.EqualFold(filepath.Ext(c.BackgroundImage), ".png") ||
		slices.Contains(build.inputs.ImageDecoders, project.ImageDecoderPNG) {
		return nil
	}
	packed, err := packLaunchLogo(filepath.Join(build.directory, "resources", filepath.FromSlash(c.Logo)))
	if err != nil {
		return fmt.Errorf("launch logo %s: %w", c.Logo, err)
	}
	build.omitted.packedLaunchLogo = packed
	return nil
}

func packLaunchLogo(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	cfg, err := png.DecodeConfig(file)
	if err != nil {
		return "", err
	}
	if cfg.Width > launchimage.MaxSide || cfg.Height > launchimage.MaxSide {
		return "", nil
	}
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	img, err := png.Decode(io.NewSectionReader(file, 0, info.Size()))
	if err != nil {
		return "", err
	}
	return launchimage.Pack(graphics.PremultipliedRGBA8(img), int(min(64<<10, info.Size()+16<<10))), nil
}

// Keep host art outside the package graph. Templates reference fixed names,
// never user paths or unvalidated strings in generated source.
func writeLaunchArt(dir, output string, platform BuildPlatform, spec *project.ProjectSpec) error {
	c, enabled := spec.LaunchSettings()
	if !enabled {
		return nil
	}
	for _, item := range [...]struct{ name, file string }{{c.Logo, "launch_logo"}, {c.BackgroundImage, "launch_background"}} {
		if item.name == "" {
			continue
		}
		name, err := project.NormalizeLocalResourcePath(item.name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(dir, "resources", filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".png" {
			var img image.Image
			switch ext {
			case ".svg":
				img, err = svg.Render(bytes.NewReader(data), svg.Options{})
			case ".webp":
				img, err = webp.Decode(bytes.NewReader(data))
			default:
				return fmt.Errorf("unsupported launch image %s", name)
			}
			if err != nil {
				return fmt.Errorf("launch image %s: %w", name, err)
			}
			var buffer bytes.Buffer
			if err := png.Encode(&buffer, img); err != nil {
				return err
			}
			data = buffer.Bytes()
		} else if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
			return fmt.Errorf("launch image %s: %w", name, err)
		}
		target := output
		switch platform {
		case BuildPlatformAndroid:
			target = filepath.Join(output, "app/src/main/res/drawable-nodpi")
		case BuildPlatformIOS:
			target = filepath.Join(output, "Assets.xcassets", item.file+".imageset")
			contents := fmt.Sprintf(`{"images":[{"filename":"%s.png","idiom":"universal","scale":"1x"}],"info":{"author":"onix","version":1}}`, item.file)
			if err := writeBuildIconFile(filepath.Join(target, "Contents.json"), []byte(contents)); err != nil {
				return err
			}
		}
		if err := writeBuildIconFile(filepath.Join(target, item.file+".png"), data); err != nil {
			return err
		}
	}
	return nil
}

func launchColors(spec *project.ProjectSpec, c project.LaunchConfig) (bg, ink, track graphics.ColorRGBA) {
	bg, _ = project.ParseColor(c.Background, 1)
	ink, _ = project.ParseColor(c.Progress.Color, 1)
	track, _ = project.ParseColor(c.Progress.TrackColor, 1)
	if spec.Launch == nil || spec.Launch.Progress.TrackColor == "" {
		track.A *= .23
	}
	bg.A = 1
	return
}

func launchTemplateVars(vars map[string]string, spec *project.ProjectSpec) {
	c, enabled := spec.LaunchSettings()
	bg, ink, track := launchColors(spec, c)
	rgb := bg.GoColor()
	vars["__LAUNCH_RGB__"] = fmt.Sprintf("#%02x%02x%02x", rgb.R, rgb.G, rgb.B)
	vars["__LAUNCH_ENABLED__"] = strconv.FormatBool(enabled)
	vars["__LAUNCH_SCALE__"] = strconv.FormatFloat(float64(c.LogoScale), 'f', -1, 32)
	vars["__LAUNCH_FIT__"] = c.Fit
	vars["__LAUNCH_DELAY__"] = strconv.Itoa(c.IndicatorDelay())
	vars["__LAUNCH_STYLE__"] = c.Progress.Style
	for name, color := range map[string]graphics.ColorRGBA{"BG": bg, "INK": ink, "TRACK": track} {
		v := color.GoColor()
		vars["__LAUNCH_"+name+"__"] = fmt.Sprintf("0x%02x%02x%02x%02x", v.A, v.R, v.G, v.B)
	}
	vars["__LAUNCH_LOGO__"], vars["__LAUNCH_IMAGE__"] = "0", "0"
	if enabled && c.Logo != "" {
		vars["__LAUNCH_LOGO__"] = "R.drawable.launch_logo"
	}
	if enabled && c.BackgroundImage != "" {
		vars["__LAUNCH_IMAGE__"] = "R.drawable.launch_background"
	}
}

//go:embed templates/features/launch.css
var webLaunchCSS string

func webLaunch(spec *project.ProjectSpec) string {
	c, enabled := spec.LaunchSettings()
	if !enabled {
		return ""
	}
	bg, ink, track := launchColors(spec, c)
	var out strings.Builder
	fmt.Fprintf(&out, `<div id="onix-launch" role="status" aria-label="Loading" style="background:%s">`, bg.String())
	if c.BackgroundImage != "" {
		fit := c.Fit
		if fit == "stretch" {
			fit = "fill"
		}
		fmt.Fprintf(&out, `<img alt="" src="launch_background.png" style="width:100%%;height:100%%;object-fit:%s">`, fit)
	}
	offset := float32(0)
	if c.Logo != "" {
		fmt.Fprintf(&out, `<img alt="" src="launch_logo.png" style="width:%gvmin;height:%gvmin;object-fit:contain">`, c.LogoScale*100, c.LogoScale*100)
		offset = c.LogoScale*50 + 7.5
	}
	if c.Progress.Style != "none" {
		fmt.Fprintf(&out, `<div class="%s" style="--offset:%gvmin;--ink:%s;--track:%s;--delay:%dms"></div>`, c.Progress.Style, offset, ink.String(), track.String(), c.IndicatorDelay())
	}
	out.WriteString("</div>")
	return out.String()
}

// The first canvas is the only visible one. Use the same window settings as
// OpenProjectWindow when the cover creates it before Go starts.
func copyWeChatTemplates(dir string, vars map[string]string, spec *project.ProjectSpec) error {
	c, enabled := spec.LaunchSettings()
	if !enabled {
		return copyTemplateDirSkipping("templates/wechat", dir, vars, true, map[string]struct{}{"runtime/launch.js": {}})
	}
	w := spec.Window
	bg, ink, track := launchColors(spec, c)
	vars["__WECHAT_LAUNCH__"] = fmt.Sprintf(`require("./runtime/launch")({"alpha":%t,"antialias":%t,"scale":%g,"maxDPR":%g,"background":[%g,%g,%g],"logo":%t,"image":%t,"logoScale":%g,"fit":%q,"style":%q,"delay":%d,"ink":[%g,%g,%g,%g],"track":[%g,%g,%g,%g]})`,
		w.Transparent, w.Antialias != nil && *w.Antialias, w.RenderScale, w.MaxDevicePixelRatio, bg.R, bg.G, bg.B,
		c.Logo != "", c.BackgroundImage != "", c.LogoScale, c.Fit, c.Progress.Style, c.IndicatorDelay(),
		ink.R, ink.G, ink.B, ink.A, track.R, track.G, track.B, track.A)
	return copyTemplateDir("templates/wechat", dir, vars, true)
}
