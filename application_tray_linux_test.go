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
		var application Application
		var app *App
		var menu dbus.BusObject
		var closed, trayOnly int
		var quit bool
		click := func(id int32) error {
			return menu.Call("com.canonical.dbusmenu.Event", 0, id, "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err
		}
		open := func() {
			app = NewApp()
			app.SetWindowSize(160, 120)
			app.SetIdleEnabled(true)
			app.SetRenderMode(RenderOnDemand)
			if app.NativeHandle() == 0 || app.Device == nil {
				t.Fatal("no native window or rendering device")
			}
			if err := application.Add(app, func() {
				if app.NativeHandle() != 0 || app.Device != nil {
					t.Fatal("closed callback ran before window destruction")
				}
				closed++
				app = nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		open()
		tray := systray.Tray{KeepAliveOnWindowClose: stay}
		tray.OnTrayOnly = func() {
			trayOnly++
			if app != nil || trayOnly != closed {
				t.Fatal("tray-only callback must follow each final window destruction exactly once")
			}
			// Reopen once, then quit on the second close.
			if err := click(int32(trayOnly + 1)); err != nil {
				t.Fatal(err)
			}
		}
		tray.Menu = []systray.Item{
			{Label: "Close", Action: func() { app.RequestClose() }},
			{Label: "Reopen", Action: open},
			{Label: "Quit", Action: func() {
				if app != nil {
					t.Fatal("tray action ran before window destruction")
				}
				quit = true
				tray.Quit()
			}},
		}
		var requested int
		application.BetweenFrames = func() error {
			if menu == nil {
				menu = conn.Object(<-watcher, "/Menu")
			}
			if app != nil && requested == closed {
				requested++
				return click(1)
			}
			return nil
		}
		if err := application.RunWithTray(&tray); err != nil {
			t.Fatal(err)
		}
		if quit != stay || (stay && (trayOnly != 2 || closed != 2)) || (!stay && (trayOnly != 0 || closed != 1)) {
			t.Fatalf("keep=%t closed=%d tray-only=%d quit=%t", stay, closed, trayOnly, quit)
		}
	}
}
