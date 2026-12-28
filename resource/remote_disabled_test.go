//go:build !js || onix_no_package_transport

package resource

import (
	"strings"
	"testing"
)

func TestRemotePackageWithoutFetcher(t *testing.T) {
	base, data := testPackage(t, BasePackage, true, nil, map[string][]byte{"main": []byte("main")})
	level, _ := testPackage(t, "level", false, []string{BasePackage}, map[string][]byte{"map": []byte("level")})
	level.URL = "https://example.invalid/level.dat"
	catalog, err := MarshalCatalog(Catalog{Version: CatalogVersion, Packages: []PackageInfo{base, level}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewMemoryManager(catalog, map[string][]byte{base.File: data})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.Load("level"); err == nil || !strings.Contains(err.Error(), "no remote package fetcher") {
		t.Fatalf("missing fetcher error in %v", err)
	}
	if manager.Loaded("level") || !manager.Loaded(BasePackage) {
		t.Fatal("failed remote load changed mounted packages")
	}
}
