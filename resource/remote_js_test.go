//go:build !onix_no_package_transport

package resource

import (
	"bytes"
	"encoding/hex"
	"syscall/js"
	"testing"

	storage "github.com/onix-engine/onix/fs"
)

func TestJSRemoteCache(t *testing.T) {
	if !bundledJSFile && !js.Global().Get("indexedDB").Truthy() {
		t.Skip("requires browser IndexedDB")
	}
	base, b := testPackage(t, BasePackage, true, nil, map[string][]byte{"root": []byte("base")})
	level, l := testPackage(t, "level", false, []string{"base"}, map[string][]byte{"level": bytes.Repeat([]byte("map"), 70000)})
	level.URL = "https://example.invalid/level.dat"
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, level}})
	if err != nil {
		t.Fatal(err)
	}
	open := func() *Manager {
		m, err := NewJSManager(catalog, map[string]js.Value{base.File: testArray(b)})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	key := "onix/packages/" + hex.EncodeToString(level.SHA256[:]) + Extension
	store := storage.Default()
	_ = store.Remove(key)
	defer store.Remove(key)
	saved := js.Global().Get("__onixReadPackage")
	defer js.Global().Set("__onixReadPackage", saved)
	requests := 0
	transport := js.FuncOf(func(_ js.Value, args []js.Value) any { requests++; args[3].Invoke(testArray(l)); return nil })
	defer transport.Release()
	js.Global().Set("__onixReadPackage", transport)
	m := open()
	if err := m.Preload("level"); err != nil || m.Loaded("level") {
		t.Fatal("preload", err)
	}
	if err := m.Load("level"); err != nil {
		t.Fatal(err)
	}
	if requests != 1 || m.packageNamed("level").mounted.reader.verified != nil {
		t.Fatal("expected one verified download")
	}
	m.Close()
	m = open()
	if err := m.Load("level"); err != nil || requests != 1 {
		t.Fatal("persistent cache missed", err)
	}
	if data, err := m.ReadFile("level"); err != nil || len(data) != 210000 {
		t.Fatal(err)
	}
	m.Close()
	if err := store.WriteFile(key, make([]byte, len(l))); err != nil {
		t.Fatal(err)
	}
	m = open()
	defer m.Close()
	if err := m.Load("level"); err != nil || requests != 2 {
		t.Fatal("cache repair failed", err)
	}
}
