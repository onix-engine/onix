package syntax

import (
	"archive/zip"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"weak"

	textmate "github.com/eugenioenko/textmate-go"
	"github.com/eugenioenko/textmate-go/grammars"
)

//go:generate python3 pack_grammars.py

//go:embed grammars.zip
var grammarAssets string

var grammarFiles = sync.OnceValues(func() (*zip.Reader, error) {
	return zip.NewReader(strings.NewReader(grammarAssets), int64(len(grammarAssets)))
})

// Both sets of keys come from the embedded catalog. Open documents own the
// compiled grammars, and their registries own the raw rules for lazy includes.
var grammarCache = struct {
	compiled map[string]weak.Pointer[textmate.Grammar]
	raw      map[string]weak.Pointer[textmate.RawGrammar]
	recent   *textmate.Grammar
	expiry   *time.Timer
	rawMu    sync.Mutex // External includes may load while a document is tokenizing.
	sync.Mutex
}{
	compiled: make(map[string]weak.Pointer[textmate.Grammar]),
	raw:      make(map[string]weak.Pointer[textmate.RawGrammar]),
}

func detectLanguage(filename string) (string, string) {
	if strings.EqualFold(filename, "vimdoc") {
		return "vimdoc", "text.vim-help"
	}
	if strings.EqualFold(filepath.Ext(filename), ".txt") && !strings.EqualFold(filepath.Base(filename), "CMakeLists.txt") {
		return "", ""
	}
	info, ok := grammars.InfoForFilename(filename)
	if !ok {
		info, ok = grammars.InfoForID(filename)
	}
	if !ok {
		info, ok = grammars.InfoForAlias(filename)
	}
	if !ok || info.ID == "common-lisp" {
		// The upstream catalog groups Emacs files with Common Lisp. Onix
		// ships their dedicated grammar, including compound file suffixes.
		base := strings.TrimPrefix(strings.ToLower(filepath.Base(strings.TrimSpace(filename))), ".")
		for {
			switch base {
			case "el", "elc", "eld", "elisp", "emacs-lisp", "spacemacs", "_emacs", "emacs", "emacs.desktop", "abbrev_defs", "project.ede", "cask", "eask", "easkfile", "gnus", "viper":
				return "emacs-lisp", "source.emacs.lisp"
			}
			_, suffix, found := strings.Cut(base, ".")
			if !found {
				break
			}
			base = suffix
		}
	}
	return info.ID, info.ScopeName
}

func loadGrammar(scope string) (*textmate.Grammar, error) {
	if scope == "" {
		return nil, nil
	}
	grammarCache.Lock()
	defer grammarCache.Unlock()
	if grammar := grammarCache.compiled[scope].Value(); grammar != nil {
		return grammar, nil
	}
	registry := textmate.NewRegistry(textmate.RegistryOptions{
		LoadGrammar: loadRawGrammar,
		HasGrammar: func(scope string) bool {
			return scope == "text.vim-help" || scope == "source.emacs.lisp" || grammars.Has(scope)
		},
	})
	grammar, err := registry.LoadGrammar(scope)
	if err != nil {
		registry.Dispose()
		return nil, fmt.Errorf("syntax grammar %s: %w", scope, err)
	}
	grammarCache.compiled[scope] = weak.Make(grammar)
	return grammar, nil
}

func loadRawGrammar(scope string) (*textmate.RawGrammar, error) {
	grammarCache.rawMu.Lock()
	defer grammarCache.rawMu.Unlock()
	if raw := grammarCache.raw[scope].Value(); raw != nil {
		return raw, nil
	}
	var source fs.FS = resources
	name := "resources/grammars/vimdoc.json"
	if scope != "text.vim-help" {
		files, err := grammarFiles()
		if err != nil {
			return nil, err
		}
		source, name = files, scope
	}
	data, err := fs.ReadFile(source, name)
	if errors.Is(err, fs.ErrNotExist) && scope != "text.vim-help" {
		return nil, nil // Optional include outside the embedded catalog.
	}
	if err != nil {
		return nil, err
	}
	raw, err := textmate.ParseRawGrammar(data)
	if err == nil {
		grammarCache.raw[scope] = weak.Make(raw)
	}
	return raw, err
}

// CloseKeepingGrammar releases the document and lets another document reuse its
// compiled grammar across GCs. Only the most recently closed grammar stays warm.
func (d *Document) CloseKeepingGrammar(grace time.Duration) {
	grammar := d.grammar
	d.Close()
	if grammar == nil || grace <= 0 {
		return
	}
	grammarCache.Lock()
	defer grammarCache.Unlock()
	if grammarCache.expiry != nil {
		grammarCache.expiry.Stop()
	}
	grammarCache.recent = grammar
	var expiry *time.Timer
	expiry = time.AfterFunc(grace, func() {
		grammarCache.Lock()
		if grammarCache.expiry == expiry {
			grammarCache.recent, grammarCache.expiry = nil, nil
		}
		grammarCache.Unlock()
	})
	grammarCache.expiry = expiry
}

// ReleaseGrammarCache forgets shared lookup entries. Active documents keep
// their grammar, line states and captures.
func ReleaseGrammarCache() {
	grammarCache.Lock()
	if grammarCache.expiry != nil {
		grammarCache.expiry.Stop()
		grammarCache.recent, grammarCache.expiry = nil, nil
	}
	clear(grammarCache.compiled)
	grammarCache.rawMu.Lock()
	clear(grammarCache.raw)
	grammarCache.rawMu.Unlock()
	grammarCache.Unlock()
}
