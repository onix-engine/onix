//go:build wechat

// Package framestats shares the optional WeChat diagnostics between subsystems.
package framestats

import (
	"sync/atomic"
	"syscall/js"
	"time"
)

// Enable before launching Go with GameGlobal.onixFrameStats = true.
var Enabled = func() bool {
	if js.Global().Get("onixFrameStats").Truthy() {
		return true
	}
	global := js.Global().Get("GameGlobal")
	return global.Type() == js.TypeObject && global.Get("onixFrameStats").Truthy()
}()

var Upload atomic.Int64

func StartUpload() time.Time {
	if Enabled {
		return time.Now()
	}
	return time.Time{}
}

func EndUpload(start time.Time) {
	if Enabled {
		Upload.Add(int64(time.Since(start)))
	}
}
