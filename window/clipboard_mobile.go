//go:build android || ios || openharmony

package window

func (c *Context) writeClipboardText(string) bool { return false }
func (c *Context) ClipboardText() (string, bool)  { return "", false }
