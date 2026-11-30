//go:build js && !wechat

package window

func (c *Context) SetClipboardText(text string, complete func(bool)) {
	if c == nil || !c.Get("isSecureContext").Truthy() {
		if complete != nil {
			complete(false)
		}
		return
	}
	clipboard := c.Get("navigator").Get("clipboard")
	if !clipboard.Truthy() {
		if complete != nil {
			complete(false)
		}
		return
	}
	success, failure := c.clipboardCallbacks(complete)
	clipboard.Call("writeText", text).Call("then", success, failure)
}

func (c *Context) ClipboardText() (string, bool) { return "", false }
