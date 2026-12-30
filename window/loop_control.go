package window

import (
	"sync"
	"sync/atomic"
	"time"
)

type loopControl struct {
	firstGameFrame func()
	wake           func()
	idleDeadline   func() (time.Time, bool)
	wakeMutex      sync.Mutex
	frameRequest   atomic.Bool
	launching      bool
	gamePresented  bool
}

func (c *loopControl) RequestFrame()          { c.frameRequest.Store(true); c.Wake() }
func (c *loopControl) FrameRequested() bool   { return c.frameRequest.Load() }
func (c *loopControl) TakeFrameRequest() bool { return c.frameRequest.Swap(false) }

// SetIdleDeadline installs the loop-thread scheduler's next idle deadline.
// A zero deadline with idle=true means wait until a platform event or Wake.
func (c *loopControl) SetIdleDeadline(deadline func() (time.Time, bool)) { c.idleDeadline = deadline }

// Wake interrupts native idle waits and is safe to call from other goroutines.
func (c *loopControl) Wake() {
	c.wakeMutex.Lock()
	if c.wake != nil {
		c.wake()
	}
	c.wakeMutex.Unlock()
}

func (c *loopControl) idleWait() (time.Duration, bool) {
	if c.idleDeadline == nil {
		return 0, false
	}
	deadline, idle := c.idleDeadline()
	if !idle {
		return 0, false
	}
	if deadline.IsZero() {
		return -1, true
	}
	return max(time.Until(deadline), 0), true
}

func idleTimeoutMillis(wait time.Duration) int {
	if wait < 0 {
		return -1
	}
	milliseconds := wait / time.Millisecond
	if wait%time.Millisecond != 0 {
		milliseconds++
	}
	return int(min(milliseconds, time.Duration(2147483647)))
}

// BeginLaunch excludes cover submissions from the first game frame notification.
// All launch transitions run on the owning loop thread.
func (c *loopControl) BeginLaunch(afterPresent func()) {
	c.launching, c.gamePresented, c.firstGameFrame = true, false, afterPresent
}

func (c *loopControl) EndLaunch() { c.launching = false }

// CancelLaunch drops the pending callback when the window closes during loading.
func (c *loopControl) CancelLaunch() {
	c.launching, c.firstGameFrame = false, nil
}

// didPresent is called only after a successful swap on a live surface.
func (c *loopControl) didPresent() bool {
	if c.gamePresented || c.launching {
		return false
	}
	c.gamePresented = true
	if callback := c.firstGameFrame; callback != nil {
		c.firstGameFrame = nil
		callback()
	}
	return true
}
