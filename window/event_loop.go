//go:build cgo && (windows || (darwin && !ios) || (linux && !android && !openharmony && !onix_drm))

package window

import "time"

type loopWindow struct {
	context *Context
	frame   func() (bool, error)
	closed  func()
}

// EventLoop runs native windows on one OS thread. Every window retains its own
// rendering context, input queue and idle deadline. Add windows between frames.
type EventLoop struct {
	BetweenFrames func() error
	// OnReopen handles macOS Dock and Finder requests when no windows remain.
	OnReopen func()
	windows  []loopWindow
	waiter   eventWaiter
}

func (l *EventLoop) Add(context *Context, frame func() (bool, error), closed func()) {
	l.windows = append(l.windows, loopWindow{context: context, frame: frame, closed: closed})
}

func (l *EventLoop) close(index int) {
	w := l.windows[index]
	copy(l.windows[index:], l.windows[index+1:])
	l.windows[len(l.windows)-1] = loopWindow{}
	l.windows = l.windows[:len(l.windows)-1]
	if w.closed != nil {
		w.context.ActivateRender()
		w.closed()
	}
}

// Close releases every remaining window, including after an update error.
func (l *EventLoop) Close() {
	for len(l.windows) != 0 {
		l.close(len(l.windows) - 1)
	}
}

func (l *EventLoop) Run() error {
	return l.run(nil)
}

// SystemTray is implemented by *systray.Tray. Keeping the interface here
// lets applications without a tray omit its platform dependencies.
type SystemTray interface {
	Open() error
	Dispatch(window interface{ Wake() }) bool
	Close()
}

// RunWithTray shares the UI thread with a tray, even with no windows.
func (l *EventLoop) RunWithTray(tray SystemTray) error {
	if err := tray.Open(); err != nil {
		l.Close()
		return err
	}
	defer tray.Close()
	if l.OnReopen != nil {
		setReopenEnabled(true)
		defer setReopenEnabled(false)
	}
	return l.run(tray)
}

func (l *EventLoop) run(tray SystemTray) error {
	defer l.Close()
	// Dispatch after polling native events and before sleeping. A tray action
	// may add a first window or close the last one.
	wait := false
	for {
		if len(l.windows) == 0 {
			if tray == nil {
				return nil
			}
			enterTrayMode()
			for len(l.windows) == 0 {
				if !tray.Dispatch(nil) {
					return nil
				}
				if len(l.windows) == 0 && l.OnReopen != nil && takeReopen() {
					l.OnReopen()
				}
			}
			wait = false
		}
		if tray != nil {
			if !tray.Dispatch(l.windows[0].context) {
				return nil
			}
			if len(l.windows) == 0 {
				continue
			}
		}
		if wait {
			l.waiter.wait(l.windows, l.waitDuration())
		}
		if err := l.runFrameBatch(); err != nil {
			return err
		}
		wait = true
	}
}

func (l *EventLoop) dispatchFrames() error {
	for i := 0; i < len(l.windows); {
		w := &l.windows[i]
		c := w.context
		c.ActivateRender()
		if err := c.pollFrame(); err != nil {
			return err
		}
		if c.shouldClose {
			l.close(i)
			continue
		}
		if c.frameVisible() {
			wait, idle := c.idleWait()
			if (!idle || wait == 0) && c.framePacer.ready(time.Now()) {
				rendered, err := w.frame()
				if err != nil {
					return err
				}
				if rendered {
					if err := c.presentFrame(); err != nil {
						return err
					}
					c.didPresent()
				}
			}
		}
		if c.shouldClose {
			l.close(i)
			continue
		}
		i++
	}
	if l.BetweenFrames != nil {
		return l.BetweenFrames()
	}
	return nil
}

func (l *EventLoop) waitDuration() time.Duration {
	wait := time.Duration(-1)
	now := time.Now()
	for _, w := range l.windows {
		c := w.context
		if c.shouldClose {
			return 0
		}
		if !c.frameVisible() {
			continue
		}
		next, idle := c.idleWait()
		if !idle || next == 0 {
			next = max(0, c.framePacer.nextFrame.Sub(now))
		}
		if next >= 0 && (wait < 0 || next < wait) {
			wait = next
		}
	}
	return wait
}
