//go:build wechat

// Package startup reports milestones to the WeChat launcher until first present.
package startup

import "syscall/js"

func Mark(name string) {
	if fn := js.Global().Get("__onixStartup"); fn.Type() == js.TypeFunction {
		fn.Invoke(name)
	}
}
