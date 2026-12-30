package editor

import (
	"fmt"
	"path"
	"reflect"
	"strings"
	"time"

	"github.com/onix-engine/onix/project"
)

// Emit the window metadata as literals so opening the window depends on
// neither the shared catalog nor a runtime JSON decoder.
func writeLaunchWindow[T project.WindowConfig | project.SizeConfig](out *strings.Builder, config T) {
	v := reflect.ValueOf(config)
	fmt.Fprintf(out, "project.%s{", v.Type().Name())
	for i := 0; i < v.NumField(); i++ {
		value := v.Field(i)
		if value.IsZero() {
			continue
		}
		fmt.Fprintf(out, "%s:", v.Type().Field(i).Name)
		switch value.Kind() {
		case reflect.Pointer:
			fmt.Fprintf(out, "new(%v)", value.Elem())
		case reflect.String:
			fmt.Fprintf(out, "%q", value.String())
		default:
			fmt.Fprint(out, value)
		}
		out.WriteString(",")
	}
	out.WriteString("}")
}

func writeModuleLaunch(body *strings.Builder, imports map[string]string, spec *project.ProjectSpec, iconDecoder string) {
	c, enabled := spec.LaunchSettings()
	var assets strings.Builder
	if enabled {
		for _, image := range [...]struct{ field, name string }{{"Logo", c.Logo}, {"BackgroundImage", c.BackgroundImage}} {
			if image.name == "" {
				continue
			}
			imports["_"] = "embed"
			fmt.Fprintf(body, "\n//go:embed %q\nvar onixLaunch%s []byte\n", "resources/"+image.name, image.field)
			ext := strings.ToLower(path.Ext(image.name))[1:]
			codec := "graphics" + ext
			imports[codec] = "github.com/onix-engine/onix/graphics/codec/" + ext
			extra := ""
			if ext == "svg" {
				imports["launchsvg"] = "github.com/onix-engine/onix/images/svg"
				extra = "launchsvg.Options{},"
			}
			decode := fmt.Sprintf("func()(*graphics.Texture,error){return %s.Decode(onixLaunch%s,%sgraphics.TextureOptions{Usage:graphics.ResourceUsageDefault,PremultiplyAlpha:true})}", codec, image.field, extra)
			if image.field == "Logo" {
				fmt.Fprintf(&assets, "config.Screen.SetProjectLogo(%s)\n", decode)
			} else {
				fmt.Fprintf(&assets, "config.Screen.BackgroundImage=%s\n", decode)
			}
		}
	}
	body.WriteString("\nfunc OnixLaunch() onix.ModuleLaunch {\nconfig:=onix.ModuleLaunch{Registry:OnixRegistry, Install:OnixInstallSystems,Options:OnixModuleOptions,\nWindow:")
	writeLaunchWindow(body, spec.Window)
	body.WriteString(",\nViewport:")
	writeLaunchWindow(body, spec.Viewport)
	body.WriteString(",\n}\n")
	if iconDecoder != "" {
		fmt.Fprintf(body, "config.SetIconDecoder(%s)\n", iconDecoder)
	}
	if enabled {
		bg, ink, track := launchColors(spec, c)
		fmt.Fprintf(body, "if !onix.HostLaunchScreen { config.Screen=&onix.LaunchScreen{\nBackground:%#v,LogoScale:%g,Fit:%q,Style:%q,Delay:%d,\nColor:%#v, TrackColor:%#v,\n}\n%s}\n", bg, c.LogoScale, c.Fit, c.Progress.Style, time.Duration(c.IndicatorDelay())*time.Millisecond, ink, track, assets.String())
	}
	body.WriteString("return config\n}\n")
	if !enabled {
		body.WriteString(runWithoutLaunch)
		return
	}
	body.WriteString("\nfunc OnixRun(app *onix.App) error { return app.RunModules[OnixContentProfile](OnixLaunch()) }\n")
}

// Select the entry at generation time. A runtime branch in RunModules would
// keep the asynchronous scene preloader linked even with the screen disabled.
const runWithoutLaunch = `
func OnixRun(app *onix.App) error {
	compiled, source, err := onix.OpenModuleProject()
	if err != nil { return err }
	registry, err := OnixRegistry()
	if err != nil { return err }
	if err := OnixInstallSystems(app); err != nil { return err }
	if err := OnixOpenWindow(app, compiled.Spec, source); err != nil { return err }
	if _, err := app.LoadModules[OnixContentProfile](compiled, registry, OnixModuleOptions(source)); err != nil {
		app.Destroy()
		return err
	}
	return app.Run()
}
`
