package window

import "syscall/js"

// Each clipboard operation settles once. Release both JS references when it does.
func (c *Context) clipboardCallbacks(complete func(bool)) (success, failure js.Func) {
	finish := func(written bool) {
		success.Release()
		failure.Release()
		if complete != nil {
			complete(written)
			c.RequestFrame()
		}
	}
	success = js.FuncOf(func(js.Value, []js.Value) any {
		finish(true)
		return nil
	})
	failure = js.FuncOf(func(js.Value, []js.Value) any {
		finish(false)
		return nil
	})
	return
}
