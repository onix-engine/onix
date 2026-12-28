package resource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestManagerLoadsRequiredAndDependentPackages(t *testing.T) {
	base, baseData := testPackage(t, BasePackage, true, nil, map[string][]byte{
		"game/resources/project.json": []byte(`{"window":{"title":"Test"}}`),
	})
	shared, sharedData := testPackage(t, "shared", false, []string{BasePackage}, map[string][]byte{
		"shared/common.txt": []byte("common"),
	})
	dlc, dlcData := testPackage(t, "chapter-1", false, []string{BasePackage, "shared"}, map[string][]byte{
		"game/resources/chapter-1/level.txt": []byte("level"),
	})
	catalog := Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, dlc, shared}}
	catalogData, err := MarshalCatalog(catalog)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewMemoryManager(catalogData, map[string][]byte{
		base.File:   baseData,
		shared.File: sharedData,
		dlc.File:    dlcData,
	})
	if err != nil {
		t.Fatalf("create manager: %v", err)
	}
	defer manager.Close()
	if !manager.Loaded(BasePackage) || manager.Loaded("shared") || manager.Loaded("chapter-1") {
		t.Fatalf("unexpected initially loaded packages")
	}
	if data, err := manager.ReadFile("game/resources/project.json"); err != nil || len(data) == 0 {
		t.Fatalf("read base file: data=%q err=%v", data, err)
	}
	if _, err := manager.ReadFile("game/resources/chapter-1/level.txt"); !errors.Is(err, ErrPackageNotLoaded) {
		t.Fatalf("optional file error = %v, want ErrPackageNotLoaded", err)
	}
	if err := manager.Load("chapter-1"); err != nil {
		t.Fatalf("load dependent package: %v", err)
	}
	if !manager.Loaded("shared") || !manager.Loaded("chapter-1") {
		t.Fatalf("package dependencies were not loaded")
	}
	if data, err := fs.ReadFile(manager, "game/resources/chapter-1/level.txt"); err != nil || string(data) != "level" {
		t.Fatalf("read optional file: data=%q err=%v", data, err)
	}
}

func TestManagerDetectsPackageDataMismatchOnAccess(t *testing.T) {
	base, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"project.json": []byte("{}")})
	catalogData, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base}})
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 0xff
	manager, err := NewMemoryManager(catalogData, map[string][]byte{base.File: data})
	if err != nil {
		t.Fatalf("open structurally valid package: %v", err)
	}
	defer manager.Close()
	if _, err := manager.ReadFile("project.json"); err == nil {
		t.Fatal("manager read corrupt package data")
	}
}

func TestManagerMountsDownloadedPackageBytes(t *testing.T) {
	base, baseData := testPackage(t, BasePackage, true, nil, map[string][]byte{"base.txt": []byte("base")})
	extra, extraData := testPackage(t, "extra", false, []string{BasePackage}, map[string][]byte{"extra.txt": []byte("extra")})
	catalogData, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, extra}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewMemoryManager(catalogData, map[string][]byte{base.File: baseData})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.MountBytes("extra", extraData); err != nil {
		t.Fatalf("mount downloaded package: %v", err)
	}
	if data, err := manager.ReadFile("extra.txt"); err != nil || string(data) != "extra" {
		t.Fatalf("read mounted package: data=%q err=%v", data, err)
	}
}

func TestCatalogRejectsDependencyCycle(t *testing.T) {
	base, _ := testPackage(t, BasePackage, true, []string{"extra"}, map[string][]byte{"base.txt": []byte("base")})
	extra, _ := testPackage(t, "extra", false, []string{BasePackage}, map[string][]byte{"extra.txt": []byte("extra")})
	catalog := Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, extra}}
	if err := catalog.Validate(); err == nil {
		t.Fatal("catalog accepted a dependency cycle")
	}
}

func TestSetDefaultManagerLoadsNamedPackage(t *testing.T) {
	base, baseData := testPackage(t, BasePackage, true, nil, map[string][]byte{
		"resources/project.json": []byte("{}"),
		"shared/font.txt":        []byte("font"),
	})
	extra, extraData := testPackage(t, "extra", false, []string{BasePackage}, map[string][]byte{"extra.txt": []byte("extra")})
	catalogData, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, extra}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewMemoryManager(catalogData, map[string][]byte{base.File: baseData, extra.File: extraData})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := SetDefault(manager); err != nil {
		t.Fatal(err)
	}
	source, ok := Default()
	if !ok || source != manager {
		t.Fatal("default did not retain the project root")
	}
	for name, want := range map[string]string{
		"resources/project.json": "{}",
		"shared/font.txt":        "font",
	} {
		data, err := fs.ReadFile(source, name)
		if err != nil || string(data) != want {
			t.Errorf("read mapped project file %s: data=%q err=%v", name, data, err)
		}
	}
	if err := PreloadDefaultPackage("extra"); err != nil || manager.Loaded("extra") {
		t.Fatal("preloading must leave the optional package unmounted", err)
	}
	if err := LoadDefaultPackage("extra"); err != nil {
		t.Fatal(err)
	}
	if !manager.Loaded("extra") {
		t.Fatal("default manager did not load named package")
	}
}

func TestManagerUnloadsOptionalPackagesAndDependencies(t *testing.T) {
	base, baseData := testPackage(t, BasePackage, true, nil, map[string][]byte{"base.txt": []byte("base")})
	shared, sharedData := testPackage(t, "shared", false, []string{BasePackage}, map[string][]byte{"shared.txt": []byte("shared")})
	extra, extraData := testPackage(t, "extra", false, []string{BasePackage, "shared"}, map[string][]byte{"extra.txt": []byte("extra")})
	catalogData, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, extra, shared}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewMemoryManager(catalogData, map[string][]byte{base.File: baseData, shared.File: sharedData, extra.File: extraData})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.Load("extra"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Unload("extra"); err != nil {
		t.Fatal(err)
	}
	if manager.Loaded("extra") || manager.Loaded("shared") || !manager.Loaded(BasePackage) {
		t.Fatalf("unexpected residency after unload: %+v", manager.Statistics())
	}
}

func TestManagerBlobPinsPackageUntilClosed(t *testing.T) {
	base, baseData := testPackage(t, BasePackage, true, nil, map[string][]byte{"base.txt": []byte("base")})
	extra, extraData := testPackage(t, "extra", false, []string{BasePackage}, map[string][]byte{"extra.txt": []byte("extra")})
	catalogData, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, extra}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewMemoryManager(catalogData, map[string][]byte{base.File: baseData, extra.File: extraData})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.Load("extra"); err != nil {
		t.Fatal(err)
	}
	blob, err := manager.OpenBlob("extra.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Unload("extra"); !errors.Is(err, ErrPackageInUse) {
		t.Fatalf("unload pinned package error = %v", err)
	}
	if err := blob.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Unload("extra"); err != nil {
		t.Fatal(err)
	}
}

type packageCloseCount int

func (n *packageCloseCount) Close() error {
	*n++
	return nil
}

func TestManagerClosedDuringLoadReleasesSource(t *testing.T) {
	base, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"base.txt": []byte("base")})
	catalog := Catalog{Version: CatalogVersion, Packages: []PackageInfo{base}}
	var closes packageCloseCount
	var manager *Manager
	manager, err := NewManager(catalog, func(context.Context, PackageInfo) (PackageSource, error) {
		// Close after loading starts but before the package can be mounted.
		if err := manager.Close(); err != nil {
			return PackageSource{}, err
		}
		return PackageSource{ReaderAt: bytes.NewReader(data), Size: int64(len(data)), Closer: &closes}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.LoadRequired(); !errors.Is(err, fs.ErrClosed) {
		t.Fatalf("load returned %v, want fs.ErrClosed", err)
	}
	if closes != 1 || manager.Loaded(BasePackage) {
		t.Fatalf("close count = %d, loaded = %v", closes, manager.Loaded(BasePackage))
	}
}

func TestManagerLoadsWithoutBlockingReads(t *testing.T) {
	base, baseData := testPackage(t, BasePackage, true, nil, map[string][]byte{"base.txt": []byte("base")})
	extra, extraData := testPackage(t, "extra", false, []string{BasePackage}, map[string][]byte{"extra.txt": []byte("extra")})
	catalog := Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, extra}}
	started := make(chan struct{})
	release := make(chan struct{})
	manager, err := NewManager(catalog, func(_ context.Context, info PackageInfo) (PackageSource, error) {
		data := baseData
		if info.Name == "extra" {
			close(started)
			<-release
			data = extraData
		}
		return PackageSource{ReaderAt: newMemorySource(data), Size: int64(len(data))}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.LoadRequired(); err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		if err := manager.Load("extra"); err != nil {
			t.Errorf("load extra: %v", err)
		}
	}()
	<-started
	done := make(chan error, 1)
	go func() {
		_, err := manager.ReadFile("base.txt")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("base resource read blocked behind optional package loader")
	}
	close(release)
	wait.Wait()
}

func testPackage(t *testing.T, name string, required bool, dependencies []string, files map[string][]byte) (PackageInfo, []byte) {
	t.Helper()
	var output bytes.Buffer
	result, err := Pack(&output, byteInputs(files))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(output.Bytes())
	return PackageInfo{
		Name:         name,
		File:         name + Extension,
		SHA256:       digest,
		Size:         int64(output.Len()),
		Required:     required,
		Dependencies: dependencies,
		Assets:       result.Assets,
	}, output.Bytes()
}

func TestBasePackageReaderPinsAndValidates(t *testing.T) {
	info, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"a/b": []byte("payload")})
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{info}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, CatalogFile), catalog, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, info.File), data, 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenBasePackage(dir)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := reader.OpenBlob("a/b")
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.OpenBlob("a/b"); !errors.Is(err, fs.ErrClosed) {
		t.Fatal(err)
	}
	got, err := blob.Bytes()
	if err != nil || string(got) != "payload" {
		t.Fatalf("pinned bytes %q, %v", got, err)
	}
	if err := blob.Close(); err != nil {
		t.Fatal(err)
	}
	if reader.closer != nil {
		t.Fatal("backing file still open")
	}
	data[len(data)-1] ^= 0xff
	reader, err = NewMemoryBasePackage(catalog, data)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.ReadFile("a/b"); err == nil {
		t.Fatal("corrupt bytes accepted")
	}
	if _, err := NewMemoryBasePackage(catalog, data[:len(data)-1]); err == nil {
		t.Fatal("truncated package accepted")
	}
}

func TestBaseCatalogRejectsConflictingPaths(t *testing.T) {
	info, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"a": {}, "a.b": {}, "b/x": {}})
	raw, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{info}})
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("b/x"), []byte("a/x"), 1)
	if _, err := NewMemoryBasePackage(raw, data); err == nil {
		t.Fatal("file/directory collision accepted")
	}
}

func TestManagerKeepsCallerCatalogIndependent(t *testing.T) {
	catalog := testCatalog()
	m, err := NewManager(catalog, func(context.Context, PackageInfo) (PackageSource, error) { return PackageSource{}, fs.ErrNotExist })
	if err != nil {
		t.Fatal(err)
	}
	catalog.Packages[0].Assets[0].Path = "changed"
	catalog.Packages[1].Dependencies[0] = "changed"
	catalog.Packages[1].Name = "changed"
	if _, ok := m.findAsset("resources/project.json"); !ok {
		t.Fatal("caller mutation changed manager index")
	}
	if got := m.Catalog().Packages[1]; got.Name != "chapter" || got.Dependencies[0] != BasePackage {
		t.Fatalf("caller mutation leaked: %+v", got)
	}
	entries, err := fs.ReadDir(m, "resources")
	if err != nil || len(entries) != 2 || entries[0].Name() != "chapter" || entries[1].Name() != "project.json" {
		t.Fatalf("merged directory %v, %v", entries, err)
	}
}
