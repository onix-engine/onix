//go:build wechat

package window

func (c *Context) SetClipboardText(text string, complete func(bool)) {
	if c == nil || !c.wx.Truthy() {
		if complete != nil {
			complete(false)
		}
		return
	}
	options := c.Get("Object").New()
	options.Set("data", text)
	success, failure := c.clipboardCallbacks(complete)
	options.Set("success", success)
	options.Set("fail", failure)
	c.wx.Call("setClipboardData", options)
}

func (c *Context) ClipboardText() (string, bool) { return "", false }
