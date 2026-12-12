package syntax

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/onix-engine/onix/internal/textmate"
	"github.com/onix-engine/onix/text/piecetree"
)

// ScopeMapping assigns a TextMate scope to a capture name or language ID.
type ScopeMapping struct {
	Name, Scope string
}

// Definitions configures capture and language scopes. Later entries with the
// same name take precedence. Treat the slices as read-only once used for painting.
type Definitions struct {
	Captures, SourceScopes []ScopeMapping
}

func DefaultDefinitions() *Definitions { return &defaultDefinitions }

func (d *Definitions) WithOverrides(overrides *Definitions) *Definitions {
	return &Definitions{
		Captures:     slices.Concat(d.Captures, overrides.Captures),
		SourceScopes: slices.Concat(d.SourceScopes, overrides.SourceScopes),
	}
}

// Scope returns the longest matching dot-separated capture prefix.
func (d *Definitions) Scope(capture string) string {
	best := -1
	scope := ""
	for i := len(d.Captures) - 1; i >= 0; i-- {
		entry := d.Captures[i]
		if entry.Name == capture {
			return entry.Scope
		}
		n := len(entry.Name)
		if n > best && n < len(capture) && capture[n] == '.' && strings.HasPrefix(capture, entry.Name) {
			best, scope = n, entry.Scope
		}
	}
	return scope
}

func (d *Definitions) SourceScope(language string) string {
	for i := len(d.SourceScopes) - 1; i >= 0; i-- {
		if entry := d.SourceScopes[i]; entry.Name == language {
			return entry.Scope
		}
	}
	return ""
}

type Token struct {
	Capture    string
	Scopes     string // Space-separated TextMate scopes, outermost first.
	CSS        string
	Start, End int
	Style      Style
}

type tokenKey struct {
	capture, scopes string
}

type tokenStyle struct {
	css   string
	style Style
}

// Capture is a render-neutral UTF-8 byte range. Scopes preserves the full
// TextMate scope stack; Capture is its coarse category for editor behavior.
type Capture struct {
	Capture, Scopes    string
	StartByte, EndByte uint32
}

// TokenRange indexes a shared lexical category by its UTF-8 byte range.
type TokenRange struct {
	Start, End, Kind uint32
}

// TokenSet borrows the ranges and category dictionary until the next document update or paint.
type TokenSet struct {
	Ranges []TokenRange
	Kinds  []Token
}

// AppendTo expands tokens for consumers that require an owned slice.
func (s TokenSet) AppendTo(dst []Token) []Token {
	dst = slices.Grow(dst, len(s.Ranges))
	for _, r := range s.Ranges {
		token := s.Kinds[r.Kind]
		token.Start, token.End = int(r.Start), int(r.End)
		dst = append(dst, token)
	}
	return dst
}

type lexicalLine struct {
	endState          *textmate.State
	start, tokenStart int
}

// Document caches each line's ending state and tokens. Updates tokenize from
// the first changed line until the unchanged suffix has the same start state.
// Its buffers are reused; a Document belongs to one worker.
type Document struct {
	grammar            *textmate.Grammar
	scopes             map[textmate.Scope]uint32
	filename, language string
	source             piecetree.Snapshot
	painter            Painter
	lineScratch        []lexicalLine
	spans              []textmate.Span
	ranges, scratch    []TokenRange
	captures           []Capture
	kinds              []Token
	lines              []lexicalLine
	tokens             []Token
	retokenized        int
	initialized        bool
	styled             bool
}

func (d *Document) Language() string { return d.language }
func (d *Document) Close()           { *d = Document{} }

// Update detects file extensions or language IDs. Unknown languages stay plain.
func (d *Document) Update[V piecetree.Value](filename string, value V) error {
	source := piecetree.Text(value)
	if d.initialized && d.filename == filename && d.source == source {
		d.retokenized = 0
		return nil
	}
	start, oldEnd, newEnd := d.source.ChangedRange(source)
	return d.UpdateRange(filename, source, start, oldEnd, newEnd)
}

// UpdateSnapshot is the worker interface for immutable document text.
func (d *Document) UpdateSnapshot(filename string, source piecetree.Snapshot) error {
	return d.Update(filename, source)
}

// UpdateRange accepts a known UTF-8 edit. Bytes outside the edit must be equal.
func (d *Document) UpdateRange[V piecetree.Value](filename string, value V, start, oldEnd, newEnd int) error {
	source := piecetree.Text(value)
	if start < 0 || oldEnd < start || oldEnd > d.source.Len() || newEnd < start || newEnd > source.Len() || start > source.Len() ||
		!snapshotBoundary(d.source, start) || !snapshotBoundary(d.source, oldEnd) || !snapshotBoundary(source, start) || !snapshotBoundary(source, newEnd) {
		return errors.New("invalid syntax edit range")
	}
	if d.initialized && d.filename == filename && d.source == source {
		d.retokenized = 0
		return nil
	}
	if !d.initialized || d.filename != filename {
		grammar := textmate.Select(filename, d.grammar)
		if grammar != d.grammar {
			d.grammar = grammar
			d.language = ""
			if grammar != nil {
				d.language = grammar.ID()
			}
			clear(d.scopes)
			clear(d.kinds)
			d.kinds = d.kinds[:0]
		}
		d.filename = filename
		clear(d.lines)
		clear(d.ranges)
		d.lines, d.ranges = d.lines[:0], d.ranges[:0]
		start, oldEnd, newEnd = 0, d.source.Len(), source.Len()
	}
	d.retokenized = 0
	d.styled = false
	if d.grammar != nil {
		d.tokenize(source, start, oldEnd, newEnd)
	} else {
		clear(d.lines)
		clear(d.ranges)
		d.lines, d.ranges = d.lines[:0], d.ranges[:0]
	}
	d.spans = trimBuffer(d.spans[:0], len(d.ranges))
	d.ranges = trimBuffer(d.ranges, len(d.ranges))
	d.lines = trimBuffer(d.lines, len(d.lines))
	clear(d.captures)
	d.captures = trimBuffer(d.captures[:0], len(d.ranges))
	clear(d.tokens)
	d.tokens = trimBuffer(d.tokens[:0], len(d.ranges))
	clear(d.painter.tokens)
	d.painter.tokens = trimBuffer(d.painter.tokens[:0], len(d.kinds))
	d.source, d.initialized = source, true
	return nil
}

const syntaxLineBudget = 20_000

// Most lines begin and end in the root state. Only transitions spanning a
// newline need persistent storage, and continuation lines share one snapshot.
func lineEnd(previous *textmate.State, next textmate.State) *textmate.State {
	if next == (textmate.State{}) {
		return nil
	}
	if previous != nil && *previous == next {
		return previous
	}
	snapshot := new(textmate.State)
	*snapshot = next
	return snapshot
}

func (d *Document) tokenize(source piecetree.Snapshot, start, oldEnd, newEnd int) {
	first := 0
	if len(d.lines) != 0 {
		first, _ = slices.BinarySearchFunc(d.lines, start, func(line lexicalLine, offset int) int { return line.start - offset })
		if first == len(d.lines) || d.lines[first].start > start {
			first--
		}
	}
	pos, prefix := 0, 0
	var state *textmate.State
	if len(d.lines) != 0 {
		pos, prefix = d.lines[first].start, d.lines[first].tokenStart
	}
	if first > 0 {
		state = d.lines[first-1].endState
	}
	ranges, lines := d.scratch[:0], d.lineScratch[:0]
	lastLine, lastToken := len(d.lines), len(d.ranges)
	shift := source.Len() - d.source.Len()
	if d.scopes == nil {
		d.scopes = make(map[textmate.Scope]uint32)
	}
	for pos <= source.Len() {
		// The suffix text is unchanged by contract. Matching its incoming lexical
		// state proves that all its cached tokens and ending states remain valid.
		if pos >= newEnd && pos-shift >= oldEnd && len(lines) != 0 {
			old, found := slices.BinarySearchFunc(d.lines, pos-shift, func(line lexicalLine, offset int) int { return line.start - offset })
			if found && old > 0 && state.Equal(d.lines[old-1].endState) {
				lastLine, lastToken = old, d.lines[old].tokenStart
				break
			}
		}
		end := source.IndexByte(pos, '\n')
		if end < 0 {
			end = source.Len()
		}
		tokenStart := prefix + len(ranges)
		d.retokenized++
		if end-pos > syntaxLineBudget {
			// Keep the incoming state and avoid copying oversized snapshot lines.
			d.spans = append(d.spans[:0], textmate.Span{End: end - pos, Scope: d.grammar.RootScope()})
		} else {
			var next textmate.State
			if state != nil {
				next = *state
			} else if pos == 0 {
				next = d.grammar.Start(d.filename)
			}
			next, d.spans = d.grammar.Line(source.Slice(pos, end), next, d.spans[:0])
			state = lineEnd(state, next)
		}
		for _, span := range d.spans {
			kind, ok := d.scopes[span.Scope]
			if !ok {
				kind = uint32(len(d.kinds))
				d.scopes[span.Scope] = kind
				d.kinds = append(d.kinds, Token{Capture: span.Scope.Capture(), Scopes: span.Scope.Names(d.grammar.Root())})
			}
			ranges = append(ranges, TokenRange{Start: uint32(pos + span.Start), End: uint32(pos + span.End), Kind: kind})
		}
		lines = append(lines, lexicalLine{start: pos, tokenStart: tokenStart, endState: state})
		if end == source.Len() {
			break
		}
		pos = end + 1
	}
	// Keep the unchanged prefix and suffix in their existing arrays. A
	// same-width edit with the same token count touches only the changed lines.
	d.ranges, d.scratch = spliceTokens(d.ranges, prefix, lastToken, ranges)
	d.lines, d.lineScratch = spliceTokens(d.lines, first, lastLine, lines)
	tokenShift := prefix + len(ranges) - lastToken
	if shift != 0 {
		for i := prefix + len(ranges); i < len(d.ranges); i++ {
			d.ranges[i].Start = uint32(int(d.ranges[i].Start) + shift)
			d.ranges[i].End = uint32(int(d.ranges[i].End) + shift)
		}
	}
	if shift != 0 || tokenShift != 0 {
		for i := first + len(lines); i < len(d.lines); i++ {
			d.lines[i].start += shift
			d.lines[i].tokenStart += tokenShift
		}
	}
}

// On a full replacement the edit buffer already contains the entire result.
func spliceTokens[T any](before []T, start, end int, edited []T) ([]T, []T) {
	if start == 0 && end == len(before) {
		before, edited = edited, before
	} else {
		before = slices.Replace(before, start, end, edited...)
	}
	clear(edited)
	return before, trimBuffer(edited[:0], 0)
}

// CaptureSet borrows the unstyled ranges and category dictionary.
func (d *Document) CaptureSet() TokenSet { return TokenSet{d.ranges, d.kinds} }

// Captures borrows the expanded ranges until the next update or Close.
func (d *Document) Captures() []Capture {
	if len(d.captures) != len(d.ranges) {
		d.captures = slices.Grow(d.captures[:0], len(d.ranges))
		for _, r := range d.ranges {
			kind := d.kinds[r.Kind]
			d.captures = append(d.captures, Capture{Capture: kind.Capture, Scopes: kind.Scopes, StartByte: r.Start, EndByte: r.End})
		}
	}
	return d.captures
}

// PaintedTokens resolves the palette once per category, retaining the compact ranges.
func (d *Document) PaintedTokens(theme *Theme, definitions *Definitions) TokenSet {
	if definitions == nil {
		definitions = DefaultDefinitions()
	}
	if d.styled && d.painter.theme == theme && d.painter.definitions == definitions {
		return TokenSet{d.ranges, d.painter.tokens}
	}
	d.tokens = d.tokens[:0]
	palette := d.painter.Tokens(d.language, d.kinds, theme, definitions)
	d.styled = true
	return TokenSet{d.ranges, palette}
}

// Tokens borrows the expanded paint results until the next update or recolor.
func (d *Document) Tokens(theme *Theme, definitions *Definitions) []Token {
	paint := d.PaintedTokens(theme, definitions)
	if len(d.tokens) != len(d.ranges) {
		d.tokens = paint.AppendTo(d.tokens[:0])
	}
	return d.tokens
}

// Painter resolves lexical scopes locally, independent of the tokenizer.
type Painter struct {
	language    string
	theme       *Theme
	definitions *Definitions
	palette     map[tokenKey]tokenStyle
	tokens      []Token
}

func (p *Painter) Tokens(language string, captures []Token, theme *Theme, definitions *Definitions) []Token {
	if definitions == nil {
		definitions = DefaultDefinitions()
	}
	if p.language != language || p.theme != theme || p.definitions != definitions {
		clear(p.palette)
		p.language, p.theme, p.definitions = language, theme, definitions
	}
	if p.palette == nil {
		p.palette = make(map[tokenKey]tokenStyle)
	}
	root := definitions.SourceScope(language)
	previous := len(p.tokens)
	p.tokens = p.tokens[:0]
	for _, capture := range captures {
		key := tokenKey{capture.Capture, capture.Scopes}
		style, ok := p.palette[key]
		if !ok {
			scopes := strings.Fields(capture.Scopes)
			if root != "" && len(scopes) > 0 {
				scopes[0] = root
			}
			if len(scopes) == 0 || definitions != DefaultDefinitions() {
				scope := definitions.Scope(capture.Capture)
				if scope != "" && (len(scopes) == 0 || scope != DefaultDefinitions().Scope(capture.Capture)) {
					source := root
					if source == "" {
						source = "source." + language
					}
					if len(scopes) == 0 {
						scopes = append(scopes, source)
					}
					scopes = append(scopes, scope+"."+strings.TrimPrefix(source, "source."))
				}
			}
			style.style = theme.Resolve(scopes...)
			style.css = style.style.CSS()
			p.palette[key] = style
		}
		capture.Style, capture.CSS = style.style, style.css
		p.tokens = append(p.tokens, capture)
	}
	if len(p.tokens) < previous {
		clear(p.tokens[len(p.tokens):previous])
	}
	p.tokens = trimBuffer(p.tokens, len(captures))
	return p.tokens
}

// Keep warm storage, dropping capacity only after a substantial reduction.
func trimBuffer[T any](value []T, live int) []T {
	if cap(value) > max(4096, live*4) {
		return append([]T(nil), value...)
	}
	return value
}

func snapshotBoundary(source piecetree.Snapshot, offset int) bool {
	return offset == source.Len() || utf8.RuneStart(source.ByteAt(offset))
}
