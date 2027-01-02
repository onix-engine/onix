package input

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/onix-engine/onix/text/piecetree"
)

type TextInputKind uint8

const (
	TextInputText TextInputKind = iota
	TextInputDecimal
	TextInputInteger
)

type TextInputConfig struct {
	InitialValue   string
	Revision       uint64
	SelectionStart int
	SelectionEnd   int
	Caret          TextInputRect
	Kind           TextInputKind
	Active         bool
	Multiline      bool
}

type TextInputRect struct {
	X      float32
	Y      float32
	Width  float32
	Height float32
}

func (c TextInputConfig) Value() uint64 {
	value := c.Revision << 8
	if c.Active {
		value |= 1
	}
	if c.Multiline {
		value |= 1 << 1
	}
	value |= uint64(c.Kind) << 2
	return value
}

type TextComposition struct {
	Text   string
	Active bool
}

type TextSelection struct {
	Start int
	End   int
}

type TextCommand uint8

const (
	TextCommandBackspace TextCommand = iota + 1
	TextCommandEnter
)

type TextEdit struct {
	Text              string
	SelectionStart    int
	SelectionEnd      int
	Command           TextCommand
	DuringComposition bool
	HasSelection      bool
}

func ApplyTextEditsInRange(value string, selectionStart, selectionEnd, maxRunes int, multiline bool, edits []TextEdit) (string, int, int) {
	// A single insertion in a flat string needs no mutable tree. Keep
	// batches and invalid UTF-8 repair on the shared document path.
	if len(edits) == 1 && !edits[0].HasSelection && edits[0].Text != "" && utf8.ValidString(value) {
		length := utf8.RuneCountInString(value)
		start := min(max(0, min(selectionStart, selectionEnd)), length)
		end := min(max(0, max(selectionStart, selectionEnd)), length)
		limit := -1
		if maxRunes > 0 {
			limit = max(0, maxRunes-length+(end-start))
		}
		clean, inserted := cleanText(edits[0].Text, multiline, limit)
		caret := start + inserted
		if length != len(value) {
			removed := end - start
			start = piecetree.FromString(value).ByteOffset(start)
			end = start + piecetree.FromString(value[start:]).ByteOffset(removed)
		}
		if value[start:end] == clean {
			return value, caret, 0
		}
		return value[:start] + clean + value[end:], caret, 0
	}
	var buffer TextBuffer
	return buffer.apply(value, selectionStart, selectionEnd, maxRunes, multiline, edits, 0)
}

// ApplyTextEditsInRange applies edits through the State's reusable piece tree.
// Keeping the buffer on the active input session avoids rebuilding a rune
// slice for every key press.
func (s *State) ApplyTextEditsInRange(value string, selectionStart, selectionEnd, maxRunes int, multiline bool, edits []TextEdit) (string, int, int) {
	if s == nil {
		return ApplyTextEditsInRange(value, selectionStart, selectionEnd, maxRunes, multiline, edits)
	}
	return s.textBuffer.apply(value, selectionStart, selectionEnd, maxRunes, multiline, edits, 64)
}

// TextBuffer owns a document's piece tree and reusable input scratch space.
// Keep one per editor document; String snapshots are immutable. Do not copy it.
type TextBuffer struct {
	value   piecetree.Snapshot
	before  piecetree.Snapshot
	scratch []byte
	piecetree.Tree
	changeStart, changeOldEnd, changeNewEnd int
	initialized, valid                      bool
	segmented                               bool
	changed                                 bool
}

// Sync installs an external snapshot only when the document has changed.
func (b *TextBuffer) Sync(value string) { b.sync(value, 64) }

// ApplyTextEditsInRange uses rune selections and returns one cached snapshot
// after applying the entire batch to the tree.
func (b *TextBuffer) ApplyTextEditsInRange(value string, start, end, maxRunes int, multiline bool, edits []TextEdit) (string, int, int) {
	return b.apply(value, start, end, maxRunes, multiline, edits, 64)
}

func (b *TextBuffer) apply(value string, selectionStart, selectionEnd, maxRunes int, multiline bool, edits []TextEdit, reserve int) (string, int, int) {
	next, caret, submits := b.applyEdits(piecetree.FromString(value), selectionStart, selectionEnd, maxRunes, multiline, edits, reserve, false)
	return next.String(), caret, submits
}

// ApplyEdits publishes immutable pieces without materializing the document.
func (b *TextBuffer) ApplyEdits(value piecetree.Snapshot, start, end, maxRunes int, multiline bool, edits []TextEdit) (piecetree.Snapshot, int, int) {
	return b.applyEdits(value, start, end, maxRunes, multiline, edits, 64, true)
}
func (b *TextBuffer) applyEdits(value piecetree.Snapshot, selectionStart, selectionEnd, maxRunes int, multiline bool, edits []TextEdit, reserve int, segmented bool) (piecetree.Snapshot, int, int) {
	b.segmented = segmented
	if len(edits) == 0 {
		length := 0
		valid := false
		if b.initialized && b.valid && b.value == value {
			length, valid = b.Runes(), true
		} else if validSnapshot(value) {
			length, valid = value.Runes(), true
		}
		if valid {
			selectionStart = max(0, min(selectionStart, length))
			selectionEnd = max(0, min(selectionEnd, length))
			if selectionStart > selectionEnd {
				selectionStart, selectionEnd = selectionEnd, selectionStart
			}
			return value, selectionEnd, 0
		}
	}
	b.syncSnapshot(value, reserve)
	b.before, b.changed = value, false
	if !b.valid {
		b.scratch = b.scratch[:0]
		for part := range value.Chunks(0, value.Len()) {
			for _, r := range part {
				b.scratch = utf8.AppendRune(b.scratch, r)
			}
		}
		b.value = piecetree.FromString(string(b.scratch))
		b.Tree.Reset(b.value.String())
		b.changed = true
		b.changeStart, b.changeOldEnd, b.changeNewEnd = 0, value.Len(), b.Len()
	}
	length := b.Runes()
	selectionStart = max(0, min(selectionStart, length))
	selectionEnd = max(0, min(selectionEnd, length))
	if selectionStart > selectionEnd {
		selectionStart, selectionEnd = selectionEnd, selectionStart
	}
	caret := selectionEnd
	submits := 0
	changed := !b.valid
	for _, edit := range edits {
		if edit.HasSelection {
			selectionStart = max(0, min(edit.SelectionStart, b.Runes()))
			selectionEnd = max(0, min(edit.SelectionEnd, b.Runes()))
			if selectionStart > selectionEnd {
				selectionStart, selectionEnd = selectionEnd, selectionStart
			}
			caret = selectionEnd
			continue
		}
		if edit.Text != "" {
			limit := -1
			if maxRunes > 0 {
				limit = max(maxRunes-b.Runes()+(selectionEnd-selectionStart), 0)
			}
			removed := selectionEnd - selectionStart
			inserted := b.replaceSanitized(selectionStart, selectionEnd, edit.Text, multiline, limit)
			if inserted > 0 || removed > 0 {
				changed = true
				caret = selectionStart + inserted
				selectionStart, selectionEnd = caret, caret
			}
			continue
		}
		if edit.DuringComposition {
			continue
		}
		switch edit.Command {
		case TextCommandBackspace:
			if selectionStart != selectionEnd {
				b.delete(selectionStart, selectionEnd)
				changed = true
				caret = selectionStart
				selectionEnd = selectionStart
			} else if caret > 0 {
				b.delete(caret-1, caret)
				changed = true
				caret--
				selectionStart, selectionEnd = caret, caret
			}
		case TextCommandEnter:
			if multiline {
				if maxRunes <= 0 || b.Runes()-(selectionEnd-selectionStart) < maxRunes {
					b.replace(b.ByteOffset(selectionStart), b.ByteOffset(selectionEnd), "\n")
					changed = true
					caret = selectionStart + 1
					selectionStart, selectionEnd = caret, caret
				}
			} else {
				submits++
			}
		}
	}
	if !changed {
		b.value = value
		return value, caret, submits
	}
	b.finish()
	return b.value, caret, submits
}

func (b *TextBuffer) sync(value string, reserve int) {
	b.segmented = false
	b.syncSnapshot(piecetree.FromString(value), reserve)
}

func validSnapshot(value piecetree.Snapshot) bool {
	for part := range value.Chunks(0, value.Len()) {
		if !utf8.ValidString(part) {
			return false
		}
	}
	return true
}

func (b *TextBuffer) SyncSnapshot(value piecetree.Snapshot) {
	b.segmented = true
	b.syncSnapshot(value, 64)
}

func (b *TextBuffer) syncSnapshot(value piecetree.Snapshot, reserve int) {
	if b.initialized && b.value.Equal(value) {
		return
	}
	b.valid = validSnapshot(value)
	b.Tree.Reset(value.String())
	b.before, b.changed = piecetree.Snapshot{}, false
	if reserve > 0 {
		b.Tree.Reserve(reserve*utf8.UTFMax, 64)
	}
	b.value, b.initialized = value, true
}

func (b *TextBuffer) delete(start, end int) {
	b.replace(b.ByteOffset(start), b.ByteOffset(end), "")
}

func (b *TextBuffer) replaceSanitized(start, end int, text string, multiline bool, limit int) int {
	clean, inserted := cleanText(text, multiline, limit)
	b.replace(b.ByteOffset(start), b.ByteOffset(end), clean)
	return inserted
}

func (b *TextBuffer) finish() {
	// Deltas in history own their bytes, so compaction can reclaim deleted text.
	if b.RetainedBytes() > max(64<<10, b.Len()*3) {
		b.Tree.Compact()
		b.Tree.Reserve(256, 64)
		b.value = piecetree.FromString(b.Tree.String())
	}
	if !b.segmented {
		b.value = piecetree.FromString(b.Tree.String())
	}
	b.valid = true
	// Bound temporary storage used to repair invalid external snapshots.
	if cap(b.scratch) > 64<<10 {
		b.scratch = nil
	}
}

// ReplaceBytes applies an external byte-range edit and caches its snapshot.
func (b *TextBuffer) ReplaceBytes(start, end int, text string) {
	valid := b.valid && utf8.ValidString(text)
	b.before, b.changed = b.value, false
	b.replace(start, end, text)
	b.finish()
	b.initialized = true
	if !valid {
		b.valid = validSnapshot(b.value)
	}
}

// ApplySnapshot commits an external edit without allocating another full copy.
// The range must describe all differences from the current document.
func (b *TextBuffer) ApplySnapshot(value string, start, oldEnd, newEnd int) {
	b.before, b.changed = b.value, true
	b.changeStart, b.changeOldEnd, b.changeNewEnd = start, oldEnd, newEnd
	b.Tree.ApplySnapshot(value, start, oldEnd, newEnd)
	b.value, b.initialized, b.valid = piecetree.FromString(value), true, utf8.ValidString(value)
	b.finish()
}

// ChangedRange reports the batch's byte delta without comparing document-sized
// snapshots. It is valid only for the exact before/after pair of the last edit.
func (b *TextBuffer) ChangedRange(before, after string) (start, oldEnd, newEnd, prefixRunes int, ok bool) {
	if !b.changed || !b.before.Equal(piecetree.FromString(before)) || !b.value.Equal(piecetree.FromString(after)) {
		return
	}
	start, oldEnd, newEnd = b.changeStart, b.changeOldEnd, b.changeNewEnd
	prefixRunes = b.RuneOffset(start)
	ok = true
	return
}

func (b *TextBuffer) replace(start, end int, text string) {
	if start == end && text == "" {
		return
	}
	if !b.changed {
		b.changeStart, b.changeOldEnd, b.changeNewEnd = start, end, start+len(text)
		b.changed = true
	} else {
		b.changeStart = min(b.changeStart, start)
		b.changeOldEnd += max(0, end-b.changeNewEnd)
		b.changeNewEnd = max(b.changeNewEnd, end) + len(text) - (end - start)
	}
	b.Tree.Replace(start, end, text)
	if b.segmented {
		b.value = b.value.Replace(start, end, text)
	}
}

func sanitizeText(text string, multiline bool) string {
	clean, _ := cleanText(text, multiline, -1)
	return clean
}

// Borrow unchanged spans. Count accepted runes as we go so a limited edit
// need not scan or reserve space for the rest of a large paste.
func cleanText(text string, multiline bool, limit int) (string, int) {
	var out strings.Builder
	start, pos, count := 0, 0, 0
	for pos < len(text) && count != limit {
		at := pos
		r, n := utf8.DecodeRuneInString(text[pos:])
		pos += n
		switch {
		case r == utf8.RuneError && n == 1:
			// Collapse each run of invalid bytes to one replacement character.
			for pos < len(text) {
				next, size := utf8.DecodeRuneInString(text[pos:])
				if next != utf8.RuneError || size != 1 {
					break
				}
				pos++
			}
		case r == '\r':
			if pos < len(text) && text[pos] == '\n' {
				pos++
			}
			r = '\n'
		case !unicode.IsControl(r) || multiline && (r == '\n' || r == '\t'):
			count++
			continue
		default:
			r = -1
		}
		if start == 0 {
			size := len(text)
			if limit >= 0 && limit < size/utf8.UTFMax {
				size = limit * utf8.UTFMax
			}
			out.Grow(size)
		}
		out.WriteString(text[start:at])
		if r >= 0 && (r != '\n' || multiline) {
			out.WriteRune(r)
			count++
		}
		start = pos
	}
	if start == 0 {
		return text[:pos], count
	}
	out.WriteString(text[start:pos])
	return out.String(), count
}

// Snapshot returns the current immutable version, independent of future edits.
func (b *TextBuffer) Snapshot() piecetree.Snapshot { return b.value }
func (b *TextBuffer) String() string               { return b.value.String() }
func (b *TextBuffer) Matches(value string) bool {
	return b.initialized && b.value.Equal(piecetree.FromString(value))
}
func (b *TextBuffer) MatchesSnapshot(value piecetree.Snapshot) bool {
	return b.initialized && b.value == value
}
func (b *TextBuffer) SnapshotChangedRange(before, after piecetree.Snapshot) (start, oldEnd, newEnd, prefixRunes int, ok bool) {
	if !b.changed || b.before != before || b.value != after {
		return
	}
	return b.changeStart, b.changeOldEnd, b.changeNewEnd, b.RuneOffset(b.changeStart), true
}
