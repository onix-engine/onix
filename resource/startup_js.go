package resource

import (
	"context"
	"errors"
	"io"
	"sync"
	"syscall/js"

	"github.com/onix-engine/onix/internal/sha256"
)

// NewJSManager takes ownership of the launcher's required Uint8Arrays.
// Optional packages use the same cache and transport as NewMemoryManager.
func NewJSManager(catalogData []byte, packages map[string]js.Value) (*Manager, error) {
	catalog, err := decodeCatalog(catalogData, false)
	if err != nil {
		return nil, err
	}
	return openManager(catalog, func(ctx context.Context, state *packageState, preload bool) (PackageSource, error) {
		if data, ok := packages[state.info.File]; ok {
			return startupArray(data, state.info)
		}
		return openMissingPackage(ctx, state, preload)
	})
}

// NewJSBasePackage takes ownership of a single bundled Uint8Array.
func NewJSBasePackage(catalogData []byte, data js.Value) (*Reader, error) {
	catalog, err := parseBaseCatalog(catalogData)
	if err != nil {
		return nil, err
	}
	info := &catalog.Packages[0]
	source, err := startupArray(data, info)
	if err != nil {
		return nil, err
	}
	return openPackageReader(*info, source)
}

func startupArray(data js.Value, info *PackageInfo) (PackageSource, error) {
	if !data.InstanceOf(js.Global().Get("Uint8Array")) || int64(data.Length()) != info.Size {
		return PackageSource{}, errors.New("resource: invalid startup package " + info.File)
	}
	// Where Web Crypto is unavailable keep lazy per-asset validation, avoiding
	// a synchronous scan of the entire startup package in Wasm.
	sum, verified := webDigest(data)
	if verified && sum != info.SHA256 {
		return PackageSource{}, errors.New("resource: SHA-256 mismatch for " + info.File)
	}
	return arrayPackage(data, verified), nil
}

func webDigest(data js.Value) (sum [sha256.Size]byte, ok bool) {
	crypto := js.Global().Get("crypto")
	if !crypto.Truthy() {
		return sum, false
	}
	subtle := crypto.Get("subtle")
	if !subtle.Truthy() || subtle.Get("digest").Type() != js.TypeFunction {
		return sum, false
	}
	var promise js.Value
	if pending := js.Global().Get("__onixPackageDigests"); pending.Truthy() {
		promise = pending.Call("get", data)
	}
	if !promise.Truthy() {
		promise = subtle.Call("digest", "SHA-256", data)
	}
	result := make(chan js.Value, 1)
	callback := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			result <- js.Undefined()
		} else {
			result <- args[0]
		}
		return nil
	})
	defer callback.Release()
	promise.Call("then", callback, callback)
	value := <-result
	if !value.InstanceOf(js.Global().Get("ArrayBuffer")) {
		return sum, false
	}
	n := js.CopyBytesToGo(sum[:], js.Global().Get("Uint8Array").New(value))
	return sum, n == len(sum)
}

// Keep the immutable package in JavaScript. ReadAt copies only the requested
// range, so opening an audio stream never brings the entire clip into Wasm.
type arraySource struct {
	data   js.Value
	last   []byte
	size   int64
	offset int64
	mu     sync.Mutex
}

func arrayPackage(data js.Value, verified bool) PackageSource {
	size := int64(data.Length())
	return PackageSource{ReaderAt: &arraySource{data: data, size: size}, Size: size, verified: verified}
}

func (s *arraySource) ReadAt(dst []byte, offset int64) (int, error) {
	if offset < 0 || offset > s.size {
		return 0, io.EOF
	}
	n := js.CopyBytesToGo(dst, s.data.Call("subarray", offset, offset+int64(len(dst))))
	if n != len(dst) {
		return n, io.EOF
	}
	return n, nil
}

// Borrow the last materialized resource on repeated Bytes calls. Replacing
// this one-entry cache leaves previously returned immutable slices valid.
func (s *arraySource) borrowRange(offset, size int64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.offset == offset && int64(len(s.last)) == size {
		return s.last, nil
	}
	data := make([]byte, int(size))
	if err := readAtFull(s, data, offset); err != nil {
		return nil, err
	}
	s.offset, s.last = offset, data
	return data, nil
}
