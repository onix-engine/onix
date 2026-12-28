package resource

import (
	"context"
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrPackageNotLoaded = errors.New("resource package is not loaded")
	ErrPackageInUse     = errors.New("resource package is in use")
	ErrRequiredPackage  = errors.New("required resource package cannot be unloaded")
)

type PackageNotLoadedError struct {
	Package string
	Path    string
}

func (e *PackageNotLoadedError) Error() string {
	return "resource: package " + strconv.Quote(e.Package) + " is not loaded for " + strconv.Quote(e.Path)
}

func (e *PackageNotLoadedError) Unwrap() error { return ErrPackageNotLoaded }

type PackageSource struct {
	ReaderAt io.ReaderAt
	Closer   io.Closer
	Size     int64
	verified bool // built-in loaders only, after matching the catalog digest
}

// PackageLoader opens one package. It runs without the Manager mutex held and
// must honor cancellation whenever its backing transport supports it.
type PackageLoader func(context.Context, PackageInfo) (PackageSource, error)

type sourceLoader func(ctx context.Context, state *packageState, preload bool) (PackageSource, error)

type packageRequest struct {
	supplied *PackageSource
	preload  map[string]bool
	explicit bool
}

type packageStatus uint8

const (
	packageUnloaded packageStatus = iota
	packageLoading
	packageLoaded
)

type packageState struct {
	proof      packageProof // only the active loader reads or updates this
	wait       chan struct{}
	mounted    *mountedPackage
	info       *PackageInfo
	dependents int
	status     packageStatus
	explicit   bool
}

type mountedPackage struct {
	manager      *Manager
	reader       *Reader
	pins         int
	pendingClose bool
	closed       bool
}

type assetRef struct {
	pkg   int
	entry int
}

type Manager struct {
	loader         sourceLoader
	packages       []packageState
	assets         map[string]assetRef
	catalog        Catalog
	pinnedBlobs    int
	residentBytes  int64
	loadedPackages int
	pinnedBytes    int64
	loads          atomic.Uint64
	unloads        atomic.Uint64
	blobAcquires   atomic.Uint64
	loadNanos      atomic.Uint64
	mu             sync.Mutex
	closed         bool
}

type ManagerStatistics struct {
	LoadedPackages         int
	ResidentPackageBytes   int64
	PinnedBlobs            int
	PinnedBytes            int64
	PackageLoads           uint64
	PackageUnloads         uint64
	BlobAcquires           uint64
	PackageLoadNanoseconds uint64
}

func NewManager(catalog Catalog, loader PackageLoader) (*Manager, error) {
	if loader == nil {
		return nil, errors.New("resource: package loader is nil")
	}
	return newManager(cloneCatalog(catalog), func(ctx context.Context, state *packageState, _ bool) (PackageSource, error) {
		return loader(ctx, *state.info)
	})
}

// newManager owns the catalog and keeps the lookup table built by validation.
func newManager(catalog Catalog, loader sourceLoader) (*Manager, error) {
	assets, err := catalog.indexAssets()
	if err != nil {
		return nil, err
	}
	m := &Manager{catalog: catalog, loader: loader, assets: assets, packages: make([]packageState, len(catalog.Packages))}
	for i := range m.packages {
		m.packages[i].info = &catalog.Packages[i]
	}
	return m, nil
}

// Package states follow the catalog's strictly sorted package names.
func (m *Manager) packageNamed(name string) *packageState {
	i, ok := sort.Find(len(m.packages), func(i int) int { return strings.Compare(name, m.packages[i].info.Name) })
	if !ok {
		return nil
	}
	return &m.packages[i]
}

func openPackageFile(name string) (PackageSource, error) {
	file, err := os.Open(name)
	if err != nil {
		return PackageSource{}, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return PackageSource{}, err
	}
	return packageFromFile(file, info)
}

func readCatalogFile(directory string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(directory, CatalogFile))
	if err != nil {
		return nil, errutil.Wrap("resource: read catalog: ", err)
	}
	return data, nil
}

// OpenManager mounts bundled files from directory.
func OpenManager(directory string) (*Manager, error) {
	return openDirectoryManager(directory, openMissingPackage)
}

func openDirectoryManager(directory string, missing sourceLoader) (*Manager, error) {
	data, err := readCatalogFile(directory)
	if err != nil {
		return nil, err
	}
	catalog, err := decodeCatalog(data, false)
	if err != nil {
		return nil, err
	}
	return openManager(catalog, func(ctx context.Context, state *packageState, preload bool) (PackageSource, error) {
		info := state.info
		if err := ctx.Err(); err != nil {
			return PackageSource{}, err
		}
		if info.URL != "" {
			return missing(ctx, state, preload)
		}
		return openPackageFile(filepath.Join(directory, filepath.FromSlash(info.File)))
	})
}

// NewMemoryManager takes ownership of every package byte slice in packages.
// The slices must not be mutated for the lifetime of the Manager.
func NewMemoryManager(catalogData []byte, packages map[string][]byte) (*Manager, error) {
	return openMemoryManager(catalogData, packages, openMissingPackage)
}

func openMemoryManager(catalogData []byte, packages map[string][]byte, missing sourceLoader) (*Manager, error) {
	catalog, err := decodeCatalog(catalogData, false)
	if err != nil {
		return nil, err
	}
	return openManager(catalog, func(ctx context.Context, state *packageState, preload bool) (PackageSource, error) {
		info := state.info
		if err := ctx.Err(); err != nil {
			return PackageSource{}, err
		}
		data, ok := packages[info.File]
		if !ok {
			return missing(ctx, state, preload)
		}
		return packageBytes(data), nil
	})
}

func openManager(catalog Catalog, loader sourceLoader) (*Manager, error) {
	manager, err := newManager(catalog, loader)
	if err != nil {
		return nil, err
	}
	if err := manager.LoadRequiredContext(context.Background()); err != nil {
		_ = manager.Close()
		return nil, err
	}
	return manager, nil
}

func packageBytes(data []byte) PackageSource {
	return PackageSource{ReaderAt: newMemorySource(data), Size: int64(len(data))}
}

func cloneCatalog(catalog Catalog) Catalog {
	result := Catalog{Version: catalog.Version, Packages: make([]PackageInfo, len(catalog.Packages))}
	for index, info := range catalog.Packages {
		info.Dependencies = append([]string(nil), info.Dependencies...)
		info.Assets = append([]AssetInfo(nil), info.Assets...)
		result.Packages[index] = info
	}
	return result
}

func (m *Manager) Catalog() Catalog {
	if m == nil {
		return Catalog{}
	}
	m.mu.Lock()
	result := cloneCatalog(m.catalog)
	m.mu.Unlock()
	return result
}

func (m *Manager) Statistics() ManagerStatistics {
	if m == nil {
		return ManagerStatistics{}
	}
	m.mu.Lock()
	statistics := ManagerStatistics{
		LoadedPackages: m.loadedPackages, ResidentPackageBytes: m.residentBytes,
		PinnedBlobs: m.pinnedBlobs, PinnedBytes: m.pinnedBytes,
	}
	m.mu.Unlock()
	statistics.PackageLoads = m.loads.Load()
	statistics.PackageUnloads = m.unloads.Load()
	statistics.BlobAcquires = m.blobAcquires.Load()
	statistics.PackageLoadNanoseconds = m.loadNanos.Load()
	return statistics
}

func (m *Manager) LoadRequired() error {
	return m.LoadRequiredContext(context.Background())
}

func (m *Manager) LoadRequiredContext(ctx context.Context) error {
	if m == nil {
		return fs.ErrClosed
	}
	for _, info := range m.catalog.Packages {
		if info.Required {
			if err := m.loadContext(ctx, info.Name, packageRequest{}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Manager) Load(name string) error {
	return m.LoadContext(context.Background(), name)
}

func (m *Manager) LoadContext(ctx context.Context, name string) error {
	return m.loadContext(ctx, name, packageRequest{explicit: true})
}

// MountBytes takes ownership of data and mounts it without copying. The caller
// must not mutate data after this method is called.
func (m *Manager) MountBytes(name string, data []byte) error {
	return m.MountBytesContext(context.Background(), name, data)
}

func (m *Manager) MountBytesContext(ctx context.Context, name string, data []byte) error {
	source := packageBytes(data)
	return m.loadContext(ctx, name, packageRequest{explicit: true, supplied: &source})
}

// Preload stores the package and its dependencies locally without mounting them.
// Already mounted packages keep their current ownership.
func (m *Manager) Preload(name string) error {
	return m.PreloadContext(context.Background(), name)
}

func (m *Manager) PreloadContext(ctx context.Context, name string) error {
	return m.loadContext(ctx, name, packageRequest{preload: make(map[string]bool)})
}

func (m *Manager) loadContext(ctx context.Context, name string, req packageRequest) error {
	if m == nil {
		return fs.ErrClosed
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return fs.ErrClosed
		}
		state := m.packageNamed(name)
		if state == nil {
			m.mu.Unlock()
			return errors.New("resource: package " + strconv.Quote(name) + " is not in the catalog")
		}
		switch state.status {
		case packageLoaded:
			if req.explicit {
				state.explicit = true
			}
			m.mu.Unlock()
			return nil
		case packageLoading:
			wait := state.wait
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-wait:
				continue
			}
		}
		state.status = packageLoading
		state.wait = make(chan struct{})
		info := *state.info
		m.mu.Unlock()

		if req.preload != nil {
			err := m.preloadSource(ctx, state, req.preload)
			m.mu.Lock()
			state.status = packageUnloaded
			close(state.wait)
			state.wait = nil
			if m.closed {
				err = fs.ErrClosed
			}
			m.mu.Unlock()
			return err
		}
		started := time.Now()
		var retained int
		var loadErr error
		for _, dependency := range info.Dependencies {
			if loadErr = m.retainDependency(ctx, dependency); loadErr != nil {
				loadErr = errutil.Wrap("resource: load package "+strconv.Quote(name)+" dependency "+strconv.Quote(dependency)+": ", loadErr)
				break
			}
			retained++
		}
		var reader *Reader
		if loadErr == nil {
			var source PackageSource
			if req.supplied != nil {
				source = *req.supplied
			} else {
				source, loadErr = m.loader(ctx, state, false)
				if loadErr != nil {
					loadErr = errutil.Wrap("resource: open package "+strconv.Quote(name)+": ", loadErr)
				}
			}
			if loadErr == nil {
				reader, loadErr = openPackageReader(info, source)
			}
		}
		m.loadNanos.Add(uint64(max(time.Since(started), 0)))

		m.mu.Lock()
		wait := state.wait
		if loadErr == nil && m.closed {
			loadErr = fs.ErrClosed
		}
		if loadErr == nil {
			state.status = packageLoaded
			state.mounted = &mountedPackage{manager: m, reader: reader}
			state.explicit = state.explicit || req.explicit
			m.loadedPackages++
			m.residentBytes += info.Size
			m.loads.Add(1)
		} else {
			state.status = packageUnloaded
		}
		state.wait = nil
		close(wait)
		m.mu.Unlock()

		if loadErr != nil {
			if reader != nil {
				_ = reader.Close()
			}
			m.releaseDependencies(info.Dependencies[:retained])
			return loadErr
		}
		return nil
	}
}

func (m *Manager) preloadSource(ctx context.Context, state *packageState, seen map[string]bool) error {
	info := state.info
	for _, dependency := range info.Dependencies {
		if !seen[dependency] {
			if err := m.loadContext(ctx, dependency, packageRequest{preload: seen}); err != nil {
				return err
			}
			seen[dependency] = true
		}
	}
	source, err := m.loader(ctx, state, true)
	if err != nil {
		return errutil.Wrap("resource: preload package "+strconv.Quote(info.Name)+": ", err)
	}
	if source.Closer != nil {
		return source.Closer.Close()
	}
	return nil
}

func openPackageReader(info PackageInfo, source PackageSource) (*Reader, error) {
	closeSource := func() {
		if source.Closer != nil {
			_ = source.Closer.Close()
		}
	}
	if source.ReaderAt == nil || source.Size != info.Size {
		closeSource()
		return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " size is " + strconv.FormatInt(int64(source.Size), 10) + ", want " + strconv.FormatInt(int64(info.Size), 10))
	}
	reader, err := newReader(source.ReaderAt, source.Size, info.Assets, source.verified)
	if err != nil {
		closeSource()
		return nil, errutil.Wrap("resource: open package "+strconv.Quote(info.Name)+": ", err)
	}
	reader.closer = source.Closer
	return reader, nil
}

func (m *Manager) retainDependency(ctx context.Context, name string) error {
	for {
		if err := m.loadContext(ctx, name, packageRequest{}); err != nil {
			return err
		}
		m.mu.Lock()
		state := m.packageNamed(name)
		if state.status == packageLoaded {
			state.dependents++
			m.mu.Unlock()
			return nil
		}
		m.mu.Unlock()
	}
}

func (m *Manager) releaseDependencies(names []string) {
	var closing []*mountedPackage
	m.mu.Lock()
	for index := len(names) - 1; index >= 0; index-- {
		state := m.packageNamed(names[index])
		if state.dependents > 0 {
			state.dependents--
		}
		closing = append(closing, m.pruneLocked(state)...)
	}
	m.mu.Unlock()
	for _, mounted := range closing {
		_ = closeMountedPackage(mounted)
	}
}

func (m *Manager) Unload(name string) error {
	if m == nil {
		return fs.ErrClosed
	}
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return fs.ErrClosed
		}
		state := m.packageNamed(name)
		if state == nil {
			m.mu.Unlock()
			return errors.New("resource: package " + strconv.Quote(name) + " is not in the catalog")
		}
		if state.info.Required {
			m.mu.Unlock()
			return errutil.Wrap("resource: package "+strconv.Quote(name)+": ", ErrRequiredPackage)
		}
		if state.status == packageLoading {
			wait := state.wait
			m.mu.Unlock()
			<-wait
			continue
		}
		if state.status != packageLoaded {
			m.mu.Unlock()
			return nil
		}
		if state.dependents != 0 || state.mounted.pins != 0 {
			m.mu.Unlock()
			return errutil.Wrap("resource: package "+strconv.Quote(name)+": ", ErrPackageInUse)
		}
		state.explicit = false
		closing := m.pruneLocked(state)
		m.mu.Unlock()
		return closeMountedPackages(closing)
	}
}

func (m *Manager) pruneLocked(initial *packageState) []*mountedPackage {
	stack := []*packageState{initial}
	closing := make([]*mountedPackage, 0, 1)
	for len(stack) > 0 {
		state := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if state == nil || state.status != packageLoaded || state.info.Required || state.explicit || state.dependents != 0 || state.mounted.pins != 0 {
			continue
		}
		mounted := state.mounted
		state.status = packageUnloaded
		state.mounted = nil
		m.loadedPackages--
		m.residentBytes -= state.info.Size
		m.unloads.Add(1)
		closing = append(closing, mounted)
		for _, name := range state.info.Dependencies {
			dependency := m.packageNamed(name)
			if dependency.dependents > 0 {
				dependency.dependents--
			}
			stack = append(stack, dependency)
		}
	}
	return closing
}

func closeMountedPackages(packages []*mountedPackage) error {
	var result error
	for _, mounted := range packages {
		result = errors.Join(result, closeMountedPackage(mounted))
	}
	return result
}

func closeMountedPackage(mounted *mountedPackage) error {
	if mounted == nil || mounted.closed {
		return nil
	}
	mounted.closed = true
	return mounted.reader.Close()
}

func (m *Manager) Loaded(name string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	state := m.packageNamed(name)
	loaded := state != nil && state.status == packageLoaded
	m.mu.Unlock()
	return loaded
}

func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	var closing []*mountedPackage
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	for i := range m.packages {
		state := &m.packages[i]
		if state.status != packageLoaded || state.mounted == nil {
			continue
		}
		mounted := state.mounted
		state.status = packageUnloaded
		state.mounted = nil
		if mounted.pins == 0 {
			closing = append(closing, mounted)
		} else {
			mounted.pendingClose = true
		}
	}
	m.loadedPackages = 0
	m.residentBytes = 0
	m.mu.Unlock()
	return closeMountedPackages(closing)
}

func (m *Manager) findAsset(name string) (assetRef, bool) {
	if len(m.packages) == 1 {
		index, ok := findAssetPath(m.catalog.Packages[0].Assets, name)
		return assetRef{entry: index}, ok
	}
	ref, ok := m.assets[name]
	return ref, ok
}

func (m *Manager) OpenBlob(name string) (*Blob, error) {
	if err := validateReadPath(name); err != nil || name == "." {
		if err == nil {
			err = errors.New("is a directory")
		}
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	owner, ok := m.findAsset(name)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrClosed}
	}
	state := &m.packages[owner.pkg]
	if state.status != packageLoaded || state.mounted == nil {
		m.mu.Unlock()
		return nil, &fs.PathError{Op: "open", Path: name, Err: &PackageNotLoadedError{Package: state.info.Name, Path: name}}
	}
	mounted := state.mounted
	mounted.pins++
	m.pinnedBlobs++
	m.pinnedBytes += state.info.Assets[owner.entry].Size
	m.blobAcquires.Add(1)
	blob := mounted.reader.blob(owner.entry, mounted)
	if blob == nil {
		mounted.pins--
		m.pinnedBlobs--
		m.pinnedBytes -= state.info.Assets[owner.entry].Size
		m.mu.Unlock()
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrClosed}
	}
	m.mu.Unlock()
	return blob, nil
}

func (mounted *mountedPackage) releaseBlob(size int64) error {
	if mounted == nil || mounted.manager == nil {
		return nil
	}
	manager := mounted.manager
	manager.mu.Lock()
	if mounted.pins > 0 {
		mounted.pins--
		manager.pinnedBlobs--
		manager.pinnedBytes -= size
	}
	closeNow := mounted.pendingClose && mounted.pins == 0 && !mounted.closed
	manager.mu.Unlock()
	if closeNow {
		return closeMountedPackage(mounted)
	}
	return nil
}

func (m *Manager) ReadFile(name string) ([]byte, error) {
	blob, err := m.OpenBlob(name)
	if err != nil {
		return nil, err
	}
	defer blob.Close()
	return blob.ReadAll()
}

func (m *Manager) Open(name string) (fs.File, error) {
	if err := validateReadPath(name); err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return openMemoryFile(m, name)
}

func (m *Manager) Stat(name string) (fs.FileInfo, error) {
	if err := validateReadPath(name); err != nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: err}
	}
	owner, ok := m.findAsset(name)
	if !ok {
		if m.hasDirectory(name) {
			return fileInfo{name: path.Base(name), mode: fs.ModeDir | 0o555}, nil
		}
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrClosed}
	}
	state := &m.packages[owner.pkg]
	if state.status != packageLoaded {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: &PackageNotLoadedError{Package: state.info.Name, Path: name}}
	}
	return fileInfo{name: path.Base(name), size: state.info.Assets[owner.entry].Size, mode: 0o444}, nil
}

func (m *Manager) hasDirectory(name string) bool {
	if name == "." {
		return true
	}
	prefix := name + "/"
	for i := range m.catalog.Packages {
		if assetsHavePrefix(m.catalog.Packages[i].Assets, prefix) {
			return true
		}
	}
	return false
}

func (m *Manager) ReadDir(name string) ([]fs.DirEntry, error) {
	if err := validateReadPath(name); err != nil {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: err}
	}
	prefix := ""
	if name != "." {
		prefix = name + "/"
	}
	var entries []fs.DirEntry
	for i := range m.catalog.Packages {
		entries = appendDirectoryEntries(entries, m.catalog.Packages[i].Assets, prefix)
	}
	if len(entries) == 0 && name != "." {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	sortDirectoryEntries(entries)
	return slices.CompactFunc(entries, func(a, b fs.DirEntry) bool { return a.Name() == b.Name() }), nil
}
