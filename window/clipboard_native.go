//go:build !js && (android || ios || (cgo && (windows || linux || darwin)))

package window

// SetClipboardText reports the result to complete, if supplied.
func (c *Context) SetClipboardText(text string, complete func(bool)) {
	written := c != nil && c.writeClipboardText(text)
	if complete != nil {
		complete(written)
	}
}
