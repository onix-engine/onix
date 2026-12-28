package resource

import (
	"bytes"
	"io"
	"syscall/js"
	"testing"
)

func testArray(data []byte) js.Value {
	value := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(value, data)
	return value
}

func TestJSStartupUsesLauncherDigest(t *testing.T) {
	global := js.Global()
	crypto := global.Get("crypto")
	if !crypto.Truthy() || !crypto.Get("subtle").Truthy() {
		t.Skip("requires Web Crypto")
	}
	info, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"main": []byte("test")})
	input := testArray(data)
	pending := global.Get("WeakMap").New()
	defer global.Set("__onixPackageDigests", global.Get("__onixPackageDigests"))
	global.Set("__onixPackageDigests", pending)
	pending.Call("set", input, crypto.Get("subtle").Call("digest", "SHA-256", input))
	if source, err := startupArray(input, &info); err != nil || !source.verified {
		t.Fatal("startup digest not verified", err)
	}
	// A second hash of the valid input would hide this launcher mismatch.
	pending.Call("set", input, crypto.Get("subtle").Call("digest", "SHA-256", testArray(nil)))
	if _, err := startupArray(input, &info); err == nil {
		t.Fatal("ignored mismatched startup digest")
	}
}

func TestJSStartupPackageRanges(t *testing.T) {
	payload := bytes.Repeat([]byte{3, 5, 7, 11}, 100000)
	info, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"clip": payload, "other": []byte("other")})
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{info}})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewJSBasePackage(catalog, testArray(data))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	source := reader.source.(*arraySource)
	blob, err := reader.OpenBlob("clip")
	if err != nil {
		t.Fatal(err)
	}
	defer blob.Close()
	stream, err := blob.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := stream.Seek(151, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	small := make([]byte, 37)
	if _, err := io.ReadFull(stream, small); err != nil || !bytes.Equal(small, payload[151:188]) {
		t.Fatalf("range %v %v", small, err)
	}
	if source.last != nil {
		t.Fatal("streaming materialized clip")
	}
	borrowed, err := blob.Bytes()
	if err != nil || !bytes.Equal(borrowed, payload) {
		t.Fatal(err)
	}
	second, err := reader.OpenBlob("clip")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	again, err := second.Bytes()
	if err != nil || &again[0] != &borrowed[0] {
		t.Fatal("repeated range copied")
	}
	other, err := reader.OpenBlob("other")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if b, err := other.Bytes(); err != nil || string(b) != "other" || !bytes.Equal(borrowed, payload) {
		t.Fatal("replacement invalidated borrowed bytes")
	}
	copy, err := reader.ReadFile("clip")
	if err != nil {
		t.Fatal(err)
	}
	copy[0]++
	if !bytes.Equal(borrowed, payload) {
		t.Fatal("read returned borrowed bytes")
	}
	data[len(data)-1] ^= 1
	bad, err := NewJSBasePackage(catalog, testArray(data))
	if err == nil {
		defer bad.Close()
		if _, err := bad.ReadFile("other"); err == nil {
			t.Fatal("accepted corrupt startup data")
		}
	}
}
