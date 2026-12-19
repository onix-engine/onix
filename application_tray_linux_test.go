//go:build linux && cgo && !android && !openharmony && !onix_drm

package onix

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/onix-engine/onix/systray"
)

type trayWatcher chan string

func (w trayWatcher) RegisterStatusNotifierItem(sender dbus.Sender, _ string) *dbus.Error {
	w <- string(sender)
	return nil
}

func TestApplicationTrayWindowClose(t *testing.T) {
	if os.Getenv("ONIX_TRAY_TEST_DISPLAY") == "" {
		for _, tool := range []string{"xvfb-run", "dbus-run-session"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skip("requires " + tool)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "xvfb-run", "-a", "dbus-run-session", "--", os.Args[0], "-test.run=^TestApplicationTrayWindowClose$", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "ONIX_TRAY_TEST_DISPLAY=1", "ONIX_LINUX_BACKEND=x11")
		cmd.WaitDelay = time.Second
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("window with tray: %v\n%s", err, out)
		}
		return
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	const watcherName = "org.kde.StatusNotifierWatcher"
	watcher := make(trayWatcher, 1)
	if err := conn.Export(watcher, "/StatusNotifierWatcher", watcherName); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	for _, stay := range []bool{false, true} {
		app := NewApp()
		app.SetWindowSize(160, 120)
		app.SetIdleEnabled(true)
		app.SetRenderMode(RenderOnDemand)
		var application Application
		var menu dbus.BusObject
		var closed, quit bool
		click := func(id int32) error {
			return menu.Call("com.canonical.dbusmenu.Event", 0, id, "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err
		}
		tray := systray.Tray{KeepAliveOnWindowClose: stay}
		tray.Menu = []systray.Item{
			{Label: "Close", Action: app.RequestClose},
			{Label: "Quit", Action: func() {
				if !closed {
					t.Fatal("tray action ran before window destruction")
				}
				quit = true
				tray.Quit()
			}},
		}
		if err := application.Add(app, func() {
			closed = true
			if err := click(2); err != nil {
				t.Fatal(err)
			}
		}); err != nil {
			t.Fatal(err)
		}
		application.BetweenFrames = func() error {
			if menu == nil {
				menu = conn.Object(<-watcher, "/Menu")
				return click(1)
			}
			return nil
		}
		if err := application.RunWithTray(&tray); err != nil {
			t.Fatal(err)
		}
		if !closed || quit != stay {
			t.Fatalf("keep=%t closed=%t quit=%t", stay, closed, quit)
		}
	}
}
