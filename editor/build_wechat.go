package editor

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	webpconfig "github.com/onix-engine/onix/images/webp/config"
	"github.com/onix-engine/onix/resource"
)

// Resolve file offsets at build time so the JS loader neither parses a second
// copy of the package index nor needs loose copies of the images.
func weChatImageManifest(dir, remoteDir string, paths []string) (string, error) {
	if len(paths) == 0 {
		return "[]", nil
	}
	// The CDN may not have been published yet. Inspect the local build
	// outputs even when a startup dependency has a remote URL.
	raw, err := os.ReadFile(filepath.Join(dir, resource.CatalogFile))
	if err != nil {
		return "", err
	}
	catalog, err := resource.ParseCatalog(raw)
	if err != nil {
		return "", err
	}
	manager, err := resource.NewManager(catalog, func(_ context.Context, info resource.PackageInfo) (resource.PackageSource, error) {
		root := dir
		if info.URL != "" {
			root = remoteDir
		}
		file, err := os.Open(filepath.Join(root, info.File))
		if err != nil {
			return resource.PackageSource{}, err
		}
		return resource.PackageSource{ReaderAt: file, Closer: file, Size: info.Size}, nil
	})
	if err != nil {
		return "", err
	}
	defer manager.Close()
	if err := manager.LoadRequired(); err != nil {
		return "", err
	}
	type image struct {
		File   string `json:"file"`
		ID     string `json:"id"`
		Offset int64  `json:"offset"`
		Size   int64  `json:"size"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	files := make(map[string]string, len(paths))
	for _, path := range paths {
		files[path] = ""
	}
	for _, pkg := range catalog.Packages {
		if pkg.URL == "" && manager.Loaded(pkg.Name) {
			for _, asset := range pkg.Assets {
				if _, ok := files[asset.Path]; ok {
					files[asset.Path] = pkg.File
				}
			}
		}
	}
	images := make([]image, 0, len(paths))
	seen := make(map[resource.ContentID]bool, len(paths))
	for _, path := range paths {
		if files[path] == "" {
			return "", fmt.Errorf("WeChat startup image %q is missing from bundled startup packages", path)
		}
		blob, err := manager.OpenBlob(path)
		if err != nil {
			return "", err
		}
		id, offset := blob.ContentID(), blob.PackageOffset()
		if seen[id] {
			blob.Close()
			continue
		}
		data, err := blob.Bytes()
		if err != nil {
			blob.Close()
			return "", err
		}
		cfg, err := webpconfig.Decode(bytes.NewReader(data))
		animated := len(data) > 20 && string(data[12:16]) == "VP8X" && data[20]&2 != 0
		blob.Close()
		if err != nil || animated {
			// The build may have replaced the file with a GPU texture container.
			continue
		}
		seen[id] = true
		images = append(images, image{files[path], hex.EncodeToString(id[:]), offset, int64(len(data)), cfg.Width, cfg.Height})
	}
	data, err := json.Marshal(images)
	return string(data), err
}
