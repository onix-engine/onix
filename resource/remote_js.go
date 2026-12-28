//go:build !onix_no_package_transport

package resource

import (
	"context"
	"encoding/hex"
	"errors"
	"syscall/js"

	storage "github.com/onix-engine/onix/fs"
	"github.com/onix-engine/onix/internal/sha256"
)

// Preload may hand off the exact verified snapshot, without keeping the entire
// download alive. If GC reclaimed it, the next read validates the cache again.
type packageProof struct {
	cache    *storage.FileSystem
	snapshot js.Value
}

func openMissingPackage(ctx context.Context, state *packageState, preload bool) (PackageSource, error) {
	info := state.info
	local := bundledJSFile && info.URL == ""
	if local && preload {
		return PackageSource{}, nil
	}
	cache := storage.Default()
	var key string
	var data js.Value
	if !local {
		if state.proof.cache == cache && state.proof.snapshot.Truthy() {
			data = state.proof.snapshot.Call("deref")
			if data.Truthy() {
				if preload {
					return PackageSource{}, nil
				}
				state.proof = packageProof{}
				return arrayPackage(data, true), nil
			}
		}
		key = "onix/packages/" + hex.EncodeToString(info.SHA256[:]) + Extension
		cached, err := cache.ReadUint8Array(key)
		if err == nil && validArray(ctx, cached, info) {
			data = cached
		}
	}
	if err := ctx.Err(); err != nil {
		return PackageSource{}, err
	}
	if !data.Truthy() {
		var err error
		data, err = requestPackage(ctx, info)
		if err != nil {
			return PackageSource{}, err
		}
		if !validArray(ctx, data, info) {
			if err := ctx.Err(); err != nil {
				return PackageSource{}, err
			}
			return PackageSource{}, errors.New("resource: invalid size or SHA-256 for " + info.File)
		}
		if !local {
			// Direct loads can use the verified bytes even if storage is full.
			if err := cache.WriteUint8Array(key, data); err != nil && preload {
				return PackageSource{}, err
			}
		}
	}
	if preload {
		if weak := js.Global().Get("WeakRef"); weak.Type() == js.TypeFunction {
			state.proof = packageProof{cache: cache, snapshot: weak.New(data)}
		}
		return PackageSource{}, nil
	}
	return arrayPackage(data, true), nil
}

func validArray(ctx context.Context, data js.Value, info *PackageInfo) bool {
	if !data.InstanceOf(js.Global().Get("Uint8Array")) || int64(data.Length()) != info.Size {
		return false
	}
	if sum, ok := webDigest(data); ok {
		return sum == info.SHA256
	}
	// Insecure browser contexts and WeChat may lack Web Crypto. Keep the
	// scratch space bounded even for packages larger than the Wasm heap.
	h := sha256.New()
	buf := verifyBufferPool.Get().([]byte)
	defer verifyBufferPool.Put(buf)
	for start := 0; start < int(info.Size); start += len(buf) {
		if ctx.Err() != nil {
			return false
		}
		n := js.CopyBytesToGo(buf, data.Call("subarray", start, start+len(buf)))
		h.Write(buf[:n])
	}
	return h.Sum() == info.SHA256
}

func requestPackage(ctx context.Context, info *PackageInfo) (js.Value, error) {
	read := js.Global().Get("__onixReadPackage")
	if read.Type() != js.TypeFunction {
		return js.Undefined(), errors.New("resource: missing package transport for " + info.File)
	}
	done := make(chan js.Value, 1)
	callback := js.FuncOf(func(_ js.Value, args []js.Value) any { done <- args[0]; return nil })
	defer callback.Release()
	cancel := read.Invoke(info.File, info.URL, float64(info.Size), callback)
	select {
	case <-ctx.Done():
		cancel.Invoke()
		return js.Undefined(), ctx.Err()
	case value := <-done:
		if value.Type() == js.TypeString {
			return js.Undefined(), errors.New(value.String())
		}
		return value, nil
	}
}
