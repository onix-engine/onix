//go:build !js

package resource

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/onix-engine/onix/internal/sha256"
)

// Reuse verification only within this manager and for the same unchanged
// cache file. A cache hit after a process restart is always checked.
type packageProof struct{ file os.FileInfo }

// PackageFetcher opens the requested package stream. It must honor ctx.
// The manager owns the returned stream and verifies all bytes before use.
type PackageFetcher func(ctx context.Context, address string, size int64) (io.ReadCloser, error)

// OpenRemoteManager mounts a directory and fetches packages with a catalog URL.
func OpenRemoteManager(directory string, fetch PackageFetcher) (*Manager, error) {
	return openDirectoryManager(directory, fetch.open)
}

// NewRemoteMemoryManager takes ownership of bundled bytes and fetches missing
// packages with a catalog URL. Required packages load before this returns.
func NewRemoteMemoryManager(catalogData []byte, packages map[string][]byte, fetch PackageFetcher) (*Manager, error) {
	return openMemoryManager(catalogData, packages, fetch.open)
}

func (fetch PackageFetcher) open(ctx context.Context, state *packageState, preload bool) (PackageSource, error) {
	info := state.info
	if fetch == nil || info.URL == "" {
		return openMissingPackage(ctx, state, preload)
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return PackageSource{}, err
	}
	name := filepath.Join(root, "onix", "packages", hex.EncodeToString(info.SHA256[:])+Extension)
	file, stat := verifiedCacheFile(name, info, state.proof.file)
	if file == nil {
		state.proof.file = nil
		if err := ctx.Err(); err != nil {
			return PackageSource{}, err
		}
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return PackageSource{}, err
		}
		downloaded, err := fetch.download(ctx, info, name)
		if err != nil {
			return PackageSource{}, err
		}
		file, stat = verifiedCacheFile(name, info, downloaded)
		if file == nil {
			return PackageSource{}, errors.New("resource: cache changed while installing " + info.File)
		}
	}
	state.proof.file = stat
	if preload {
		return PackageSource{}, file.Close()
	}
	// Map the same handle that was checked, even if the path is replaced.
	source, err := packageFromFile(file, stat)
	source.verified = err == nil
	return source, err
}

func verifiedCacheFile(name string, info *PackageInfo, prev os.FileInfo) (*os.File, os.FileInfo) {
	file, err := os.Open(name)
	if err != nil {
		return nil, nil
	}
	stat, err := file.Stat()
	if err == nil && stat.Mode().IsRegular() && stat.Size() == info.Size {
		if prev != nil && prev.ModTime().Equal(stat.ModTime()) && os.SameFile(prev, stat) && sameChangeTime(prev, stat) {
			return file, stat
		}
		if err := verifyPackage(file, nil, info); err == nil {
			return file, stat
		}
	}
	file.Close()
	return nil, nil
}

func (fetch PackageFetcher) download(ctx context.Context, info *PackageInfo, name string) (os.FileInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	body, err := fetch(ctx, info.URL, info.Size)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errors.New("resource: fetcher returned no stream for " + info.File)
	}
	defer body.Close()
	file, err := os.CreateTemp(filepath.Dir(name), ".download-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	if err := verifyPackage(body, file, info); err != nil {
		file.Close()
		return nil, err
	}
	stat, err := file.Stat()
	closeErr := file.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.Rename(file.Name(), name); err != nil {
		return nil, err
	}
	// Rename updates ctime. Record the published file identity.
	published, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(stat, published) || !stat.ModTime().Equal(published.ModTime()) {
		return nil, nil
	}
	return published, nil
}

// Hash a cached file or stream a download into its temporary file in one pass.
// Do not let a response without a Content-Length exceed the catalog size.
func verifyPackage(src io.Reader, dst *os.File, info *PackageInfo) error {
	buf := verifyBufferPool.Get().([]byte)
	defer verifyBufferPool.Put(buf)
	digest := sha256.New()
	remaining := info.Size
	for {
		n, err := src.Read(buf)
		if n > 0 {
			remaining -= int64(n)
			if remaining < 0 {
				break
			}
			chunk := buf[:n]
			if dst != nil {
				if _, writeErr := dst.Write(chunk); writeErr != nil {
					return writeErr
				}
			}
			digest.Write(chunk)
		}
		if err == io.EOF {
			if remaining == 0 && digest.Sum() == info.SHA256 {
				return nil
			}
			break
		}
		if err != nil {
			return err
		}
	}
	return errors.New("resource: downloaded package size or SHA-256 mismatch for " + info.File)
}
