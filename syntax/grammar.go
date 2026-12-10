package syntax

import (
	"sync"
	"time"

	"github.com/onix-engine/onix/internal/textmate"
)

var grammarCache struct {
	recent *textmate.Grammar
	expiry *time.Timer
	sync.Mutex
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
	textmate.ReleaseCache()
	grammarCache.Unlock()
}
