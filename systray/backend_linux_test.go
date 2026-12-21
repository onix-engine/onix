//go:build linux && !android && !openharmony && !onix_drm

package systray

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	onixpng "github.com/onix-engine/onix/images/png"
	"github.com/onix-engine/onix/window/codec/png"
)

type testWatcher struct {
	registrations chan string
}

func (w testWatcher) RegisterStatusNotifierItem(sender dbus.Sender, path string) *dbus.Error {
	if path != itemPath {
		return dbus.NewError("org.onix.Error.Path", nil)
	}
	w.registrations <- string(sender)
	return nil
}

type testWindow struct{ wakes chan struct{} }

func (w *testWindow) Wake() {
	select {
	case w.wakes <- struct{}{}:
	default:
	}
}

func TestLinuxTray(t *testing.T) {
	if os.Getenv("ONIX_TRAY_PRIVATE_BUS") == "" {
		tool, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("requires dbus-run-session")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool, "--", os.Args[0], "-test.run=^TestLinuxTray$", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "ONIX_TRAY_PRIVATE_BUS=1")
		cmd.WaitDelay = time.Second
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("private bus: %v\n%s", err, out)
		}
		return
	}
	var tray Tray
	if err := tray.Open(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing watcher: %v", err)
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	watcher := testWatcher{make(chan string, 1)}
	if err := conn.Export(watcher, "/StatusNotifierWatcher", watcherName); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	icon := image.NewNRGBA(image.Rect(1, 2, 2, 3))
	icon.SetNRGBA(1, 2, color.NRGBA{R: 11, G: 22, B: 33, A: 44})
	tray.Title = "托盘"
	tray.TemplateIcon = true // macOS tinting must not change D-Bus pixel data.
	if err := tray.SetIcon(icon); err != nil {
		t.Fatal(err)
	}
	var clicks int
	unexpected := func() { t.Fatal("unexpected action") }
	tray.Menu = []Item{
		{Label: "选项", Action: unexpected, Submenu: []Item{
			{Label: "静音", Checked: true, Action: func() { clicks++ }},
			{Separator: true, Action: unexpected},
			{Label: "禁用", Disabled: true, Action: unexpected},
		}},
		{Label: "禁用组", Disabled: true, Submenu: []Item{{Label: "子项", Action: unexpected}}},
	}
	if err := tray.Open(); err != nil {
		t.Fatal(err)
	}
	defer tray.Close()
	sender := <-watcher.registrations
	obj := conn.Object(sender, itemPath)
	var props map[string]dbus.Variant
	if err := obj.Call("org.freedesktop.DBus.Properties.GetAll", 0, itemInterface).Store(&props); err != nil {
		t.Fatal(err)
	}
	var icons []pixmap
	if err := props["IconPixmap"].Store(&icons); err != nil {
		t.Fatal(err)
	}
	if props["Title"].Value() != "托盘" || len(icons) != 1 || !slices.Equal(icons[0].Data, []byte{44, 11, 22, 33}) {
		t.Fatalf("properties: %v", props)
	}
	signals := make(chan *dbus.Signal, 4)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)
	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(itemPath), dbus.WithMatchInterface(itemInterface), dbus.WithMatchMember("NewIcon")); err != nil {
		t.Fatal(err)
	}
	checkIconChange := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case signal := <-signals:
			if signal.Name != itemInterface+".NewIcon" || signal.Sender != sender {
				t.Fatalf("unexpected signal: %v", signal)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing icon change notification")
		}
		if err := obj.Call("org.freedesktop.DBus.Properties.GetAll", 0, itemInterface).Store(&props); err != nil {
			t.Fatal(err)
		}
		if err := props["IconPixmap"].Store(&icons); err != nil {
			t.Fatal(err)
		}
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 1))
	pixels.SetRGBA(1, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := onixpng.Encode(&encoded, pixels); err != nil {
		t.Fatal(err)
	}
	checkIconChange(tray.SetIconData[png.Decoder](encoded.Bytes()))
	if len(icons) != 1 || !slices.Equal(icons[0].Data, []byte{0, 0, 0, 0, 255, 255, 0, 0}) || props["IconName"].Value() != "" {
		t.Fatalf("replacement icon: %v", props)
	}
	next := tray.Icon
	if err := tray.SetIcon(&image.RGBA{}); err == nil || tray.Icon != next {
		t.Fatal("invalid image replaced the current icon")
	}
	checkIconChange(tray.SetIcon(nil))
	if len(icons) != 0 || props["IconName"].Value() != "application-x-executable" || tray.Icon != nil {
		t.Fatalf("default icon: %v", props)
	}
	menuObj := conn.Object(sender, menuPath)
	var revision uint32
	var root, sub layout
	if err := menuObj.Call(menuInterface+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&revision, &root); err != nil {
		t.Fatal(err)
	}
	if revision != 1 || len(root.Children) != 2 {
		t.Fatalf("menu: %v", root)
	}
	if err := root.Children[0].Store(&sub); err != nil {
		t.Fatal(err)
	}
	if len(sub.Children) != 3 || sub.Properties["label"].Value() != "选项" {
		t.Fatalf("submenu: %v", sub)
	}
	var group []itemProps
	if err := menuObj.Call(menuInterface+".GetGroupProperties", 0, []int32{2, 3, 4, 6}, []string{}).Store(&group); err != nil {
		t.Fatal(err)
	}
	if len(group) != 4 || group[0].Properties["toggle-state"].Value() != int32(1) || group[1].Properties["type"].Value() != "separator" || group[2].Properties["enabled"].Value() != false || group[3].Properties["enabled"].Value() != false {
		t.Fatalf("group: %v", group)
	}

	w := &testWindow{make(chan struct{}, 1)}
	if allocs := testing.AllocsPerRun(100, func() { tray.Dispatch(w) }); allocs != 0 {
		t.Fatalf("dispatch allocated %v times", allocs)
	}
	var events []menuEvent
	for id := int32(1); id <= 6; id++ {
		events = append(events, menuEvent{new(id), new("clicked"), dbus.MakeVariant(int32(0)), 0})
	}
	if err := menuObj.Call(menuInterface+".EventGroup", 0, events).Err; err != nil {
		t.Fatal(err)
	}
	<-w.wakes
	if !tray.Dispatch(w) || clicks != 1 {
		t.Fatalf("clicks=%d", clicks)
	}
	click := func(id int32) error {
		return menuObj.Call(menuInterface+".Event", 0, id, "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err
	}
	if err := click(2); err != nil {
		t.Fatal(err)
	}
	if err := tray.SetMenu([]Item{{Label: "退出", Action: tray.Quit}}); err != nil {
		t.Fatal(err)
	}
	if !tray.Dispatch(w) || clicks != 1 {
		t.Fatal("stale action called")
	}
	if tray.Dispatch(nil) {
		t.Fatal("last window must stop the tray by default")
	}
	tray.Close()

	tray.KeepAliveOnWindowClose = true
	transitions := 0
	tray.OnTrayOnly = func() {
		transitions++
		if tray.session.native.window != nil {
			t.Fatal("tray still references the closed window")
		}
	}
	if err := tray.Open(); err != nil {
		t.Fatal(err)
	}
	menuObj = conn.Object(<-watcher.registrations, menuPath)
	tray.Dispatch(w)
	if err := click(1); err != nil {
		t.Fatal(err)
	}
	if !tray.Dispatch(nil) || transitions != 1 {
		t.Fatal("missing transition to tray-only mode")
	}
	if tray.Dispatch(nil) {
		t.Fatal("quit did not stop resident tray")
	}
	tray.Close()

	go func() {
		<-watcher.registrations
		tray.Quit()
	}()
	if err := tray.Run(); err != nil {
		t.Fatal(err)
	}
	if transitions != 1 {
		t.Fatal("a windowless start caused a spurious tray-only transition")
	}
}
