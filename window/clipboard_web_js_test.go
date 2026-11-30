//go:build js && !wechat

package window

import (
	"syscall/js"
	"testing"
	"time"
)

func TestBrowserClipboardWriteCompletion(t *testing.T) {
	for _, method := range []string{"resolve", "reject"} {
		t.Run(method, func(t *testing.T) {
			object := js.Global().Get("Object")
			c := &Context{Value: object.New()}
			c.Set("isSecureContext", true)
			navigator, clipboard := object.New(), object.New()
			c.Set("navigator", navigator)
			navigator.Set("clipboard", clipboard)
			var text string
			write := js.FuncOf(func(_ js.Value, args []js.Value) any {
				text = args[0].String()
				return js.Global().Get("Promise").Call(method)
			})
			defer write.Release()
			clipboard.Set("writeText", write)
			result := make(chan bool, 1)
			c.SetClipboardText("选区🙂", func(ok bool) { result <- ok })
			select {
			case written := <-result:
				if written != (method == "resolve") || text != "选区🙂" || !c.FrameRequested() {
					t.Fatalf("clipboard %s: written=%v text=%q requested=%v", method, written, text, c.FrameRequested())
				}
			case <-time.After(time.Second):
				t.Fatal("clipboard promise did not complete")
			}
		})
	}
}
