//go:build linux && cgo && !android && !openharmony && !ios && !js && !wasm && !onix_drm

package filedialog

import (
	"net/url"
	"path/filepath"
	"strconv"

	"github.com/godbus/dbus/v5"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/window"
)

const (
	portalName      = "org.freedesktop.portal.Desktop"
	portalPath      = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalInterface = "org.freedesktop.portal.FileChooser"
)

type portalFilterRule struct {
	Pattern string
	Kind    uint32
}

type portalFilter struct {
	Name  string
	Rules []portalFilterRule
}

type portalResponse struct {
	Results map[string]dbus.Variant
	Code    uint32
}

func open(context *window.Context, options window.FileDialogOptions) ([]string, error) {
	bus, err := dbus.SessionBus()
	if err != nil {
		return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": connect to desktop portal: "+err.Error())
	}
	defer bus.Close()
	signals := make(chan *dbus.Signal, 1)
	bus.Signal(signals)
	defer bus.RemoveSignal(signals)
	if err := bus.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
	); err != nil {
		return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": subscribe to desktop portal: "+err.Error())
	}

	portalOptions := make(map[string]dbus.Variant, 5)
	portalOptions["modal"] = dbus.MakeVariant(true)
	if options.Mode == window.FileDialogFolder {
		portalOptions["directory"] = dbus.MakeVariant(true)
	} else {
		portalOptions["multiple"] = dbus.MakeVariant(options.Mode == window.FileDialogMultipleFiles)
	}
	if options.DefaultPath != "" {
		if path, pathErr := portalFileDialogPath(options.DefaultPath); pathErr == nil {
			portalOptions["current_folder"] = dbus.MakeVariant(path)
		}
	}
	if len(options.Filters) > 0 && options.Mode != window.FileDialogFolder {
		filters := make([]portalFilter, 0, len(options.Filters))
		for _, filter := range options.Filters {
			rules := make([]portalFilterRule, 0, len(filter.Extensions))
			for _, extension := range filter.Extensions {
				rules = append(rules, portalFilterRule{Kind: 0, Pattern: fileDialogGlob(extension)})
			}
			filters = append(filters, portalFilter{Name: filter.Name, Rules: rules})
		}
		portalOptions["filters"] = dbus.MakeVariant(filters)
	}

	portal := bus.Object(portalName, portalPath)
	call := portal.Call(portalInterface+".OpenFile", 0, portalParent(context), options.Title, portalOptions)
	if call.Err != nil {
		return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": open desktop portal: "+call.Err.Error())
	}
	var requestPath dbus.ObjectPath
	if err := call.Store(&requestPath); err != nil {
		return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": read desktop portal request: "+err.Error())
	}

	for signal := range signals {
		if signal == nil || signal.Path != requestPath || len(signal.Body) != 2 {
			continue
		}
		var response portalResponse
		if err := dbus.Store(signal.Body, &response.Code, &response.Results); err != nil {
			return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": decode desktop portal response: "+err.Error())
		}
		return response.paths()
	}
	return nil, nil
}

func (response portalResponse) paths() ([]string, error) {
	switch response.Code {
	case 1, 2:
		return nil, nil
	case 0:
	default:
		return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": desktop portal response code "+strconv.FormatUint(uint64(response.Code), 10))
	}
	value, ok := response.Results["uris"]
	if !ok {
		return nil, nil
	}
	uris, ok := value.Value().([]string)
	if !ok {
		return nil, errutil.WithDetail(window.ErrFileDialogUnavailable, ": desktop portal returned invalid paths")
	}
	paths := make([]string, 0, len(uris))
	for _, rawURI := range uris {
		if path, ok := fileDialogPathFromURI(rawURI); ok {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

func portalParent(context *window.Context) string {
	if context == nil {
		return ""
	}
	windowID := context.NativeX11Window()
	if windowID == 0 {
		return ""
	}
	return "x11:" + strconv.FormatUint(uint64(uint64(windowID)), 16)
}

func portalFileDialogPath(path string) ([]byte, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	path = filepath.ToSlash(absolute)
	result := make([]byte, len(path)+1)
	copy(result, path)
	return result, nil
}

func fileDialogPathFromURI(rawURI string) (string, bool) {
	parsed, err := url.Parse(rawURI)
	if err != nil || parsed.Scheme != "file" || parsed.Path == "" || parsed.Host != "" && parsed.Host != "localhost" {
		return "", false
	}
	return filepath.FromSlash(parsed.Path), true
}

func fileDialogGlob(extension string) string {
	return "*." + normalizedFileDialogExtension(extension)
}

func normalizedFileDialogExtension(extension string) string {
	if len(extension) >= 2 && extension[:2] == "*." {
		extension = extension[2:]
	}
	if len(extension) > 0 && extension[0] == '.' {
		extension = extension[1:]
	}
	return extension
}
