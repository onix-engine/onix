package fs

import "syscall/js"

// Keep binary data in its host Uint8Array when both ends are JavaScript APIs.
type arrayBackend interface {
	readArray(string) (js.Value, error)
	writeArray(string, js.Value) error
}

// ReadUint8Array returns an owned JavaScript Uint8Array without a Wasm copy.
func (f *FileSystem) ReadUint8Array(name string) (js.Value, error) {
	return f.withPath("read", name, func(name string) (js.Value, error) {
		if name == "." {
			return js.Undefined(), ErrInvalid
		}
		return f.backend.(arrayBackend).readArray(name)
	})
}

// WriteUint8Array persists a Uint8Array without staging it in Wasm memory.
func (f *FileSystem) WriteUint8Array(name string, data js.Value) error {
	_, err := f.withPath("write", name, func(name string) (struct{}, error) {
		if name == "." || !data.InstanceOf(js.Global().Get("Uint8Array")) {
			return struct{}{}, ErrInvalid
		}
		return struct{}{}, f.backend.(arrayBackend).writeArray(name, data)
	})
	return err
}

func arrayBytes(value js.Value) []byte {
	if !value.Truthy() {
		return nil
	}
	data := make([]byte, value.Length())
	js.CopyBytesToGo(data, value)
	return data
}

func byteArray(data []byte) js.Value {
	value := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(value, data)
	return value
}
