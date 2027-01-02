package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/internal/errutil"
)

const MaxFileBrowserEntries = 2000

type FileBrowserEntry struct {
	Name  string
	Path  string
	IsDir bool
}

type FileBrowser struct {
	CurrentDir       string
	SelectedPath     string
	loadedDir        string
	Extensions       []string
	loadedExtensions []string
	entries          []FileBrowserEntry
	Truncated        bool
}

func NewFileBrowser(start string, extensions ...string) (FileBrowser, error) {
	start = strings.TrimSpace(start)
	if start == "" {
		start = "."
	}
	absolute, err := filepath.Abs(start)
	if err != nil {
		return FileBrowser{}, errutil.Wrap("resolve file browser path: ", err)
	}
	selected := ""
	info, err := os.Stat(absolute)
	if err == nil && !info.IsDir() {
		selected = filepath.Clean(absolute)
		absolute = filepath.Dir(absolute)
	} else if err != nil {
		absolute = filepath.Dir(absolute)
		if info, statErr := os.Stat(absolute); statErr != nil || !info.IsDir() {
			return FileBrowser{}, errutil.Wrap("open file browser directory: ", err)
		}
	}
	browser := FileBrowser{CurrentDir: filepath.Clean(absolute), SelectedPath: selected}
	browser.Extensions = normalizeFileBrowserExtensions(extensions)
	return browser, nil
}

func (browser *FileBrowser) OpenDirectory(path string) error {
	if browser == nil {
		return errors.New("file browser is nil")
	}
	absolute, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return errutil.Wrap("resolve directory: ", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return errutil.Wrap("stat directory: ", err)
	}
	if !info.IsDir() {
		return errors.New("selected path is not a directory")
	}
	browser.CurrentDir = filepath.Clean(absolute)
	browser.SelectedPath = ""
	browser.invalidate()
	return nil
}

func (browser *FileBrowser) OpenParent() error {
	if browser == nil {
		return errors.New("file browser is nil")
	}
	parent := filepath.Dir(browser.CurrentDir)
	if parent == browser.CurrentDir {
		return nil
	}
	return browser.OpenDirectory(parent)
}

func (browser *FileBrowser) Select(path string) error {
	if browser == nil {
		return errors.New("file browser is nil")
	}
	absolute, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return errutil.Wrap("resolve selected file: ", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return errutil.Wrap("stat selected file: ", err)
	}
	if info.IsDir() {
		return browser.OpenDirectory(absolute)
	}
	if !info.Mode().IsRegular() {
		return errors.New("selected path is not a regular file")
	}
	if !browser.acceptsExtension(absolute) {
		return errors.New("file type " + strconv.Quote(filepath.Ext(absolute)) + " is not available in this browser")
	}
	browser.SelectedPath = filepath.Clean(absolute)
	return nil
}

func (browser *FileBrowser) Entries() ([]FileBrowserEntry, error) {
	if browser == nil {
		return nil, errors.New("file browser is nil")
	}
	if browser.loadedDir == browser.CurrentDir && slices.Equal(browser.loadedExtensions, browser.Extensions) {
		return slices.Clone(browser.entries), nil
	}
	// ReadDir on an open directory leaves sorting to the single pass below.
	directory, err := os.Open(browser.CurrentDir)
	if err != nil {
		return nil, errutil.Wrap("read directory: ", err)
	}
	entries, err := directory.ReadDir(-1)
	_ = directory.Close()
	if err != nil {
		return nil, errutil.Wrap("read directory: ", err)
	}
	// Until the final order is known, Path holds the lowercase sort key.
	// Resolve symlinks once and only join paths for the visible entries.
	var keys strings.Builder
	keys.Grow(min(len(entries)*8, 32<<10))
	rows := make([]FileBrowserEntry, 0, len(entries))
	for _, entry := range entries {
		dir := fileBrowserEntryIsDir(browser.CurrentDir, entry)
		name := entry.Name()
		if dir || browser.acceptsExtension(name) {
			rows = append(rows, FileBrowserEntry{Name: name, Path: fileSortKey(&keys, name), IsDir: dir})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].IsDir != rows[j].IsDir {
			return rows[i].IsDir
		}
		if rows[i].Path == rows[j].Path {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Path < rows[j].Path
	})
	browser.Truncated = len(rows) > MaxFileBrowserEntries
	if cap(rows) > MaxFileBrowserEntries {
		rows = slices.Clone(rows[:min(len(rows), MaxFileBrowserEntries)])
	}
	// Directory entries are single path components. Pack nearby paths
	// together, bounding how much storage a retained selection can pin.
	prefix := filepath.Join(browser.CurrentDir, "_")
	prefix = prefix[:len(prefix)-1]
	var paths strings.Builder
	for i := range rows {
		if paths.Cap()-paths.Len() < len(prefix)+len(rows[i].Name) {
			paths.Reset()
			paths.Grow(min(4096, (len(rows)-i)*(len(prefix)+len(rows[i].Name))))
		}
		start := paths.Len()
		paths.WriteString(prefix)
		paths.WriteString(rows[i].Name)
		rows[i].Path = paths.String()[start:]
	}
	browser.loadedDir = browser.CurrentDir
	browser.loadedExtensions = slices.Clone(browser.Extensions)
	browser.entries = rows
	return slices.Clone(rows), nil
}

func fileSortKey(keys *strings.Builder, name string) string {
	start := keys.Len()
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 128 {
			return strings.ToLower(name)
		}
		if 'A' <= c && c <= 'Z' {
			if keys.Len() == start {
				keys.WriteString(name[:i])
			}
			c += 'a' - 'A'
		} else if keys.Len() == start {
			continue
		}
		keys.WriteByte(c)
	}
	if start == keys.Len() {
		return name
	}
	return keys.String()[start:]
}

func (browser *FileBrowser) OpenValue(value string) (string, error) {
	if browser == nil {
		return "", errors.New("file browser is nil")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		value = browser.SelectedPath
	}
	if value == "" {
		return "", errors.New("no file is selected")
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(browser.CurrentDir, value)
	}
	if err := browser.Select(value); err != nil {
		return "", err
	}
	if browser.SelectedPath == "" {
		return "", errors.New("selected path is a directory")
	}
	return browser.SelectedPath, nil
}

func (browser *FileBrowser) SaveValue(value string) (string, error) {
	if browser == nil {
		return "", errors.New("file browser is nil")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("file name is empty")
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(browser.CurrentDir, value)
	}
	if filepath.Ext(value) == "" && len(browser.Extensions) == 1 {
		value += browser.Extensions[0]
	}
	if !browser.acceptsExtension(value) {
		return "", errors.New("file type " + strconv.Quote(filepath.Ext(value)) + " is not available in this browser")
	}
	absolute, err := filepath.Abs(filepath.Clean(value))
	if err != nil {
		return "", errutil.Wrap("resolve save path: ", err)
	}
	parent := filepath.Dir(absolute)
	info, err := os.Stat(parent)
	if err != nil {
		return "", errutil.Wrap("stat save directory: ", err)
	}
	if !info.IsDir() {
		return "", errors.New("save path parent is not a directory")
	}
	if info, err := os.Stat(absolute); err == nil && info.IsDir() {
		return "", errors.New("save path is a directory")
	}
	return absolute, nil
}

func (browser *FileBrowser) acceptsExtension(path string) bool {
	return len(browser.Extensions) == 0 || slices.Contains(browser.Extensions, strings.ToLower(filepath.Ext(path)))
}

func (browser *FileBrowser) invalidate() {
	browser.loadedDir = ""
	browser.loadedExtensions = nil
	browser.entries = nil
	browser.Truncated = false
}

func normalizeFileBrowserExtensions(extensions []string) []string {
	result := make([]string, 0, len(extensions))
	for _, extension := range extensions {
		extension = strings.ToLower(strings.TrimSpace(extension))
		if extension == "" {
			continue
		}
		if !strings.HasPrefix(extension, ".") {
			extension = "." + extension
		}
		if !slices.Contains(result, extension) {
			result = append(result, extension)
		}
	}
	return result
}

func fileBrowserEntryIsDir(directory string, entry os.DirEntry) bool {
	if entry.IsDir() {
		return true
	}
	if entry.Type()&os.ModeSymlink == 0 {
		return false
	}
	info, err := os.Stat(filepath.Join(directory, entry.Name()))
	return err == nil && info.IsDir()
}
