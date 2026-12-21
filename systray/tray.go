// Package systray provides native desktop menus with or without Onix windows.
package systray

import (
	"errors"
	"image"
	"sync"
	"sync/atomic"
)

// ErrUnavailable indicates that the platform or desktop has no tray service.
var ErrUnavailable = errors.New("systray: system tray unavailable")

// Item describes one menu entry. Separators and submenu parents ignore Action.
// Checked displays a check mark. Use SetMenu to reflect changes in application state.
type Item struct {
	Action    func()
	Label     string
	Submenu   []Item
	Disabled  bool
	Checked   bool
	Separator bool
}

// Tray must be configured before use and must not be copied after first use.
// Actions run on the UI thread. Only Quit may be called from other goroutines.
type Tray struct {
	Icon    image.Image
	session *session
	// OnTrayOnly runs on the UI thread once after the last window closes
	// with KeepAliveOnWindowClose. Starting without windows does not call it.
	OnTrayOnly func()
	Title      string
	Menu       []Item
	mu         sync.Mutex
	// KeepAliveOnWindowClose keeps the tray running after the last window closes.
	KeepAliveOnWindowClose bool
	// TemplateIcon lets macOS tint the icon's alpha mask in the menu bar.
	// Open and SetIcon read this flag. Other platforms ignore it.
	TemplateIcon bool
}

type session struct {
	native *backend
	menu
	quit      atomic.Bool
	hadWindow bool
}

// Run shows the tray without creating an application window. Call it from main.
func (t *Tray) Run() error {
	if err := t.Open(); err != nil {
		return err
	}
	defer t.Close()
	for t.Dispatch(nil) {
	}
	return nil
}

// Open starts the tray for an external UI loop. Pair it with Close on the same
// thread. Onix's RunWithTray handles this automatically.
func (t *Tray) Open() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session != nil {
		return errors.New("systray: already open")
	}
	if err := validateIcon(t.Icon); err != nil {
		return err
	}
	s := &session{native: new(backend), menu: menu{first: 1}}
	title := t.Title
	if title == "" {
		title = "Onix"
	}
	if err := s.native.open(title, t.Icon, t.TemplateIcon); err != nil {
		return err
	}
	if err := s.setMenu(t.Menu); err != nil {
		s.native.close()
		return err
	}
	t.session = s
	return nil
}

// Close releases the native tray and its menu. Inside an action use Quit.
func (t *Tray) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.session; s != nil {
		t.session = nil
		s.native.close()
	}
}

// Quit stops the tray and its owning RunWithTray loop. It is safe to call repeatedly.
func (t *Tray) Quit() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.session; s != nil && !s.quit.Swap(true) {
		s.native.wake()
	}
}

func validateIcon(icon image.Image) error {
	if icon == nil {
		return nil
	}
	r := icon.Bounds()
	if r.Empty() || r.Dx() <= 0 || r.Dy() <= 0 || r.Dx() > (1<<31-1)/4/r.Dy() {
		return errors.New("systray: invalid icon dimensions")
	}
	return nil
}

// IconDecoder is implemented by the Onix window/codec/png and window/codec/svg
// decoders. Its zero value must be ready to decode an icon.
type IconDecoder interface {
	DecodeIcon([]byte) (image.Image, error)
}

// SetIconData decodes an icon using the selected codec without looking up a
// registered image format. A decoding error leaves the current icon unchanged.
func (t *Tray) SetIconData[D IconDecoder](data []byte) error {
	var decoder D
	icon, err := decoder.DecodeIcon(data)
	if err != nil {
		return err
	}
	if icon == nil {
		return errors.New("systray: decoder returned no icon")
	}
	return t.SetIcon(icon)
}

// SetIcon sets the initial or current tray icon. Pass nil to restore the
// platform default. In a running application call it on the UI thread.
func (t *Tray) SetIcon(icon image.Image) error {
	if err := validateIcon(icon); err != nil {
		return err
	}
	if s := t.session; s != nil {
		if err := s.native.setIcon(icon, t.TemplateIcon); err != nil {
			return err
		}
	}
	t.Icon = icon
	return nil
}

// SetMenu replaces the entire menu, including action bindings.
func (t *Tray) SetMenu(items []Item) error {
	if s := t.session; s != nil {
		if err := s.setMenu(items); err != nil {
			return err
		}
	}
	t.Menu = items
	return nil
}

// Allocate fresh IDs so a late click cannot invoke a replacement action.
func (s *session) setMenu(items []Item) error {
	m := menu{first: s.first + int32(len(s.actions))}
	if err := s.native.setMenu(&m, items); err != nil {
		return err
	}
	s.menu = m
	return nil
}

type menu struct {
	actions []func()
	first   int32
}

func (m *menu) add(item Item, disabled bool) int32 {
	id := m.first + int32(len(m.actions))
	action := item.Action
	if disabled || item.Separator || len(item.Submenu) != 0 {
		action = nil
	}
	m.actions = append(m.actions, action)
	return id
}

// Dispatch processes menu actions between frames. With no window it waits for
// native events. A false result tells the owner to stop its event loop.
func (t *Tray) Dispatch(window interface{ Wake() }) bool {
	s := t.session
	if s == nil || s.quit.Load() {
		return false
	}
	s.native.setWindow(window)
	if window == nil && s.hadWindow {
		if !t.KeepAliveOnWindowClose {
			return false
		}
		s.hadWindow = false
		if t.OnTrayOnly != nil {
			t.OnTrayOnly()
			// The callback may have opened a window.
			return t.session == s && !s.quit.Load()
		}
	} else if window != nil {
		s.hadWindow = true
	}
	for t.session == s && !s.quit.Load() {
		id := s.native.next(window == nil)
		if id <= 0 {
			return id == 0 && !s.quit.Load()
		}
		index := id - s.first
		if index >= 0 && int(index) < len(s.actions) {
			if action := s.actions[index]; action != nil {
				action()
			}
		}
		if window == nil {
			// Give the host a chance to start a window created by the action.
			return t.session == s && !s.quit.Load()
		}
	}
	return false
}
