package ui

import (
	"testing"

	"github.com/onix-engine/onix/input"
)

func TestClipboardShortcutsPreservePressModifiers(t *testing.T) {
	for _, primary := range []input.KeyCode{input.KeyLeftControl, input.KeyLeftSuper} {
		for _, test := range []struct {
			name, value, copied string
			key                 input.KeyCode
			caret, anchor       int
		}{
			{"select all", "甲乙🙂尾", "", input.KeyA, 4, 0},
			{"copy", "甲乙🙂尾", "乙🙂", input.KeyC, 3, 1},
			{"cut", "甲尾", "乙🙂", input.KeyX, 1, 1},
			{"paste", "甲中\ncode()尾", "", input.KeyV, 9, 9},
		} {
			t.Run(test.name, func(t *testing.T) {
				state := input.NewState()
				copied := ""
				state.SetClipboard(func(value string, complete func(bool)) {
					copied = value
					if complete != nil {
						complete(true)
					}
				}, func() (string, bool) { return "中\r\ncode()", true })
				state.PressKey(primary)
				state.PressKey(test.key)
				state.ReleaseKey(test.key)
				state.ReleaseKey(primary)
				value, caret, anchor, _ := editTextValue("甲乙🙂尾", 3, 1, 0, true, nil, state, false, nil)
				if value != test.value || caret != test.caret || anchor != test.anchor || copied != test.copied {
					t.Fatalf("shortcut lost press modifiers: text=%q selection=%d:%d clipboard=%q", value, anchor, caret, copied)
				}
				state.EndFrame()
				state.PressKey(test.key)
				state.PressKey(primary)
				value, caret, anchor, _ = editTextValue("甲乙🙂尾", 3, 1, 0, true, nil, state, false, nil)
				if value != "甲乙🙂尾" || caret != 3 || anchor != 1 {
					t.Fatal("modifier pressed after the key changed the text or selection")
				}
			})
		}
	}
}

func TestAsyncCutOnlyDeletesAcknowledgedSelection(t *testing.T) {
	for _, test := range []struct {
		name, want          string
		written, move, blur bool
	}{
		{name: "success", written: true, want: "甲尾"},
		{name: "denied", want: "甲乙🙂尾"},
		{name: "caret moved", written: true, move: true, want: "甲乙🙂尾"},
		{name: "focus changed", written: true, blur: true, want: "甲乙🙂尾"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := input.NewState()
			var complete func(bool)
			state.SetClipboard(func(text string, done func(bool)) {
				if text != "乙🙂" {
					t.Fatalf("clipboard text = %q", text)
				}
				complete = done
			}, nil)
			state.PressKey(input.KeyLeftControl)
			state.PressKey(input.KeyX)
			value, caret, anchor, _ := editTextValue("甲乙🙂尾", 3, 1, 0, true, nil, state, false, nil)
			if value != "甲乙🙂尾" || caret != 3 || anchor != 1 || complete == nil {
				t.Fatalf("pending write changed text or selection: %q %d:%d", value, anchor, caret)
			}
			state.ReleaseKey(input.KeyX)
			state.ReleaseKey(input.KeyLeftControl)
			state.EndFrame()
			if test.move {
				state.PressKey(input.KeyRight)
			}
			if test.blur {
				state.BlurTextInput()
			}
			complete(test.written)
			value, caret, anchor, _ = editTextValue(value, caret, anchor, 0, true, nil, state, false, nil)
			if value != test.want {
				t.Fatalf("cut = %q, want %q", value, test.want)
			}
			if !test.written && (caret != 3 || anchor != 1) {
				t.Fatal("rejected write collapsed the selection")
			}
		})
	}
}
