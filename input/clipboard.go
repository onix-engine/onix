package input

import (
	"sync/atomic"

	"github.com/onix-engine/onix/text/piecetree"
)

type clipboardCut struct {
	source     piecetree.Snapshot
	start, end int
	result     atomic.Int32
}

func (cut *clipboardCut) complete(ok bool) {
	if ok {
		cut.result.Store(1)
	} else {
		cut.result.Store(-1)
	}
}

// CutSelection returns true once a clipboard write succeeds for the current
// text and selection. Focus changes cancel any outstanding cut.
func (s *State) CutSelection(source piecetree.Snapshot, start, end int, requested bool) bool {
	cut := s.pendingCut
	if cut != nil && (source != cut.source || start != cut.start || end != cut.end || s.Composing()) {
		s.pendingCut = nil
		cut = nil
	}
	if requested && start < end && !s.Composing() {
		cut = &clipboardCut{source: source, start: start, end: end}
		s.pendingCut = cut
		s.SetClipboardText(source.Slice(source.ByteOffset(start), source.ByteOffset(end)), cut.complete)
	}
	if cut != nil {
		if result := cut.result.Load(); result != 0 {
			s.pendingCut = nil
			return result > 0
		}
	}
	return false
}
