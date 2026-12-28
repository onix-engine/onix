//go:build !js

package resource

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/onix-engine/onix/resource/remote"
)

func isolatedPackageCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData"} {
		t.Setenv(key, dir)
	}
	root, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "onix", "packages")
}

func TestRemotePackagePreloadOfflineAndRepair(t *testing.T) {
	cache := isolatedPackageCache(t)
	base, b := testPackage(t, BasePackage, true, nil, map[string][]byte{"main": []byte("main")})
	common, c := testPackage(t, "common", false, []string{BasePackage}, map[string][]byte{"shared": []byte("shared")})
	level, l := testPackage(t, "level", false, []string{BasePackage, "common"}, map[string][]byte{"map": []byte("level")})
	var downloads atomic.Int32
	var offline atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/common.dat":
			w.Write(c)
		case "/level.dat":
			w.Write(l)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	common.URL, level.URL = server.URL+"/common.dat", server.URL+"/level.dat"
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, common, level}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewRemoteMemoryManager(catalog, map[string][]byte{base.File: b}, remote.Fetch)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Preload("level"); err != nil {
		t.Fatal(err)
	}
	if downloads.Load() != 2 || manager.Loaded("common") || manager.Loaded("level") || manager.Statistics().PackageLoads != 1 {
		t.Fatal("preload should only cache the two remote packages")
	}
	manager.Close()
	offline.Store(true)
	dir := t.TempDir()
	for name, data := range map[string][]byte{base.File: b, CatalogFile: catalog} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	manager, err = OpenRemoteManager(dir, remote.Fetch)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.Load("level"); err != nil {
		t.Fatal(err)
	}
	if manager.packageNamed("level").mounted.reader.verified != nil {
		t.Fatal("verified package still schedules per-asset checks")
	}
	if data, err := manager.ReadFile("map"); err != nil || string(data) != "level" || !manager.Loaded("common") || downloads.Load() != 2 {
		t.Fatal("offline load", err)
	}
	if err := manager.Unload("level"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cache, hex.EncodeToString(level.SHA256[:])+Extension)
	if err := os.WriteFile(file, make([]byte, len(l)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := manager.Load("level"); err == nil || manager.Loaded("common") {
		t.Fatal("corrupt cache accepted or dependency leaked")
	}
	offline.Store(false)
	if err := manager.Load("level"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, l) || downloads.Load() != 4 {
		t.Fatal("cache was not repaired", err)
	}
}

func TestVerifiedCacheRejectsReplacementWithSameSizeAndTime(t *testing.T) {
	info, data := testPackage(t, "level", false, nil, map[string][]byte{"map": []byte("level")})
	name := filepath.Join(t.TempDir(), info.File)
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, proof := verifiedCacheFile(name, &info, nil)
	if file == nil {
		t.Fatal("valid cache rejected")
	}
	file.Close()
	replacement := name + ".new"
	data[len(data)-1] ^= 1
	if err := os.WriteFile(replacement, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, proof.ModTime(), proof.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, name); err != nil {
		t.Fatal(err)
	}
	if file, _ := verifiedCacheFile(name, &info, proof); file != nil {
		file.Close()
		t.Fatal("reused verification after replacement")
	}
}

func TestRemotePackageRejectsBadDownloadAndRetries(t *testing.T) {
	cache := isolatedPackageCache(t)
	base, b := testPackage(t, BasePackage, true, nil, map[string][]byte{"main": []byte("main")})
	level, l := testPackage(t, "level", false, []string{BasePackage}, map[string][]byte{"map": []byte("level")})
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch attempts.Add(1) {
		case 1:
			w.Write(l[:len(l)-1])
		case 2:
			w.Write(make([]byte, len(l)))
		default:
			w.Write(l)
		}
	}))
	defer server.Close()
	level.URL = server.URL
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, level}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewRemoteMemoryManager(catalog, map[string][]byte{base.File: b}, remote.Fetch)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.PreloadContext(ctx, "level"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for range 2 {
		if err := m.Preload("level"); err == nil {
			t.Fatal("accepted bad download")
		}
		if files, err := os.ReadDir(cache); err != nil || len(files) != 0 {
			t.Fatal("left bad download in cache", files, err)
		}
	}
	if err := m.Load("level"); err != nil {
		t.Fatal(err)
	}
}

func TestRemotePackagePreloadConcurrentLoad(t *testing.T) {
	isolatedPackageCache(t)
	base, b := testPackage(t, BasePackage, true, nil, map[string][]byte{"main": []byte("main")})
	level, l := testPackage(t, "level", false, []string{BasePackage}, map[string][]byte{"map": []byte("level")})
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		w.Write(l)
	}))
	defer server.Close()
	level.URL = server.URL
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, level}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewRemoteMemoryManager(catalog, map[string][]byte{base.File: b}, remote.Fetch)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	done := make(chan error, 2)
	go func() { done <- m.Preload("level") }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	go func() { done <- m.Load("level") }()
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 || !m.Loaded("level") {
		t.Fatal("expected one download and one mounted level")
	}
}

func TestRemotePackageRequiredUsesInjectedFetcher(t *testing.T) {
	cache := isolatedPackageCache(t)
	base, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"main": []byte("main")})
	level, raw := testPackage(t, "level", true, []string{BasePackage}, map[string][]byte{"map": []byte("level")})
	level.URL = "https://example.invalid/level.dat"
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, level}})
	if err != nil {
		t.Fatal(err)
	}
	bundled := map[string][]byte{base.File: data}
	var calls int
	fetch := func(ctx context.Context, address string, size int64) (io.ReadCloser, error) {
		calls++
		if address != level.URL || size != level.Size {
			t.Fatalf("unexpected request %s %d", address, size)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing download deadline")
		}
		if calls == 1 {
			return io.NopCloser(io.MultiReader(bytes.NewReader(raw), bytes.NewReader([]byte{0}))), nil
		}
		return io.NopCloser(bytes.NewReader(raw)), nil
	}
	if _, err = NewRemoteMemoryManager(catalog, bundled, fetch); err == nil {
		t.Fatal("accepted oversized stream")
	}
	if files, err := os.ReadDir(cache); err != nil || len(files) != 0 {
		t.Fatal("incomplete download left files", files, err)
	}
	m, err := NewRemoteMemoryManager(catalog, bundled, fetch)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if calls != 2 || !m.Loaded("level") {
		t.Fatalf("required package not loaded at startup, calls %d", calls)
	}
	if _, err := NewMemoryManager(catalog, bundled); err == nil {
		t.Fatal("local manager inherited another manager's fetcher or cache")
	}
}
