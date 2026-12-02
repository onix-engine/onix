package syntax

import (
	"fmt"
	"hash/maphash"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/onix-engine/onix/text/piecetree"

	textmate "github.com/eugenioenko/textmate-go"
)

// Definitions maps lexical token categories to TextMate scopes. The longest
// capture prefix wins, so function.method.call can inherit function.method.
type Definitions struct {
	Captures     map[string]string `json:"captures"`
	SourceScopes map[string]string `json:"sourceScopes"`
}

func ParseDefinitions(data []byte) (*Definitions, error) {
	var definitions Definitions
	if err := decodeJSON(data, &definitions); err != nil {
		return nil, err
	}
	return &definitions, nil
}

var defaultDefinitions = sync.OnceValue(func() *Definitions {
	data, err := resources.ReadFile("resources/highlights.json")
	if err != nil {
		panic(err)
	}
	definitions, err := ParseDefinitions(data)
	if err != nil {
		panic(err)
	}
	return definitions
})

func DefaultDefinitions() *Definitions { return defaultDefinitions() }

func (d *Definitions) WithOverrides(overrides *Definitions) *Definitions {
	result := &Definitions{Captures: maps.Clone(d.Captures), SourceScopes: maps.Clone(d.SourceScopes)}
	maps.Copy(result.Captures, overrides.Captures)
	maps.Copy(result.SourceScopes, overrides.SourceScopes)
	return result
}

func (d *Definitions) Scope(capture string) string {
	for {
		if scope, ok := d.Captures[capture]; ok {
			return scope
		}
		end := strings.LastIndexByte(capture, '.')
		if end < 0 {
			return ""
		}
		capture = capture[:end]
	}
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
	endState          *textmate.StateStack
	start, tokenStart int
}

// Document caches each line's ending state and tokens. Updates tokenize from
// the first changed line until the unchanged suffix has the same start state.
// Its buffers are reused; a Document belongs to one worker.
type Document struct {
	grammar            *textmate.Grammar
	scopes             map[*textmate.ScopeStack]uint32
	kindIDs            map[tokenKey]uint32
	filename, language string
	source             piecetree.Snapshot
	painter            Painter
	lineScratch        []lexicalLine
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
		return fmt.Errorf("invalid syntax edit range")
	}
	if d.initialized && d.filename == filename && d.source == source {
		d.retokenized = 0
		return nil
	}
	if !d.initialized || d.filename != filename {
		language, scope := detectLanguage(filename)
		if d.grammar == nil || language != d.language {
			grammar, err := loadGrammar(scope)
			if err != nil {
				return err
			}
			d.grammar = grammar
			clear(d.scopes)
			clear(d.kindIDs)
			clear(d.kinds)
			d.kinds = d.kinds[:0]
		}
		d.language, d.filename = language, filename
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

var lineHashSeed = maphash.MakeSeed()

// Repeated short lines (braces, blank lines, markup) share a result only
// within this edit and only with the exact same incoming grammar state.
type lineMemo struct {
	state  *textmate.StateStack
	text   string
	result textmate.LineResult
}

func tokenizeLine(grammar *textmate.Grammar, memo *[32]lineMemo, text string, state *textmate.StateStack) textmate.LineResult {
	var entry *lineMemo
	if len(text) <= 128 {
		entry = &memo[maphash.String(lineHashSeed, text)%uint64(len(memo))]
		if entry.state == state && entry.text == text && entry.result.RuleStack != nil {
			return entry.result
		}
	}
	result := grammar.TokenizeLineWithOptions(text, state, textmate.TokenizeOptions{MaxLineBytes: syntaxLineBudget})
	if entry != nil && !result.Stopped {
		*entry = lineMemo{state: state, text: text, result: result}
	}
	return result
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
	var state *textmate.StateStack
	if len(d.lines) != 0 {
		pos, prefix = d.lines[first].start, d.lines[first].tokenStart
	}
	if first > 0 {
		state = d.lines[first-1].endState
	}
	ranges, lines := d.scratch[:0], d.lineScratch[:0]
	lastLine, lastToken := len(d.lines), len(d.ranges)
	shift := source.Len() - d.source.Len()
	var memo [32]lineMemo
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
		// The tokenizer's long-line fallback only needs the incoming state and
		// a length beyond its budget. Bound copies even for a fragmented,
		// document-sized generated line, then extend its fallback token below.
		text := source.Slice(pos, min(end, pos+syntaxLineBudget+1))
		tokenStart := prefix + len(ranges)
		result := tokenizeLine(d.grammar, &memo, text, state)
		d.retokenized++
		// Convert monotonically increasing rune offsets in one pass. The editor and
		// wire protocol use bytes, including for CJK and astral Unicode characters.
		runePos, bytePos := 0, 0
		toByte := func(target int) int {
			for runePos < target && bytePos < len(text) {
				_, size := utf8.DecodeRuneInString(text[bytePos:])
				bytePos += size
				runePos++
			}
			return bytePos
		}
		for _, token := range result.Tokens {
			begin, finish := toByte(token.Start), toByte(token.End)
			if end-pos > syntaxLineBudget {
				begin, finish = 0, end-pos
			}
			if begin == finish {
				continue
			}
			if d.scopes == nil {
				d.scopes = make(map[*textmate.ScopeStack]uint32)
				d.kindIDs = make(map[tokenKey]uint32)
			}
			kind, ok := d.scopes[token.ScopeStack]
			if !ok {
				key := tokenKey{capture: lexicalCategory(token), scopes: strings.Join(token.Scopes, " ")}
				kind, ok = d.kindIDs[key]
				if !ok {
					kind = uint32(len(d.kinds))
					d.kindIDs[key] = kind
					d.kinds = append(d.kinds, Token{Capture: key.capture, Scopes: key.scopes})
				}
				d.scopes[token.ScopeStack] = kind
			}
			ranges = append(ranges, TokenRange{Start: uint32(pos + begin), End: uint32(pos + finish), Kind: kind})
		}
		state = result.RuleStack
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

func lexicalCategory(token textmate.Token) string {
	// Bracket matching must ignore comment/string delimiters as well as bodies.
	ignored := ""
	for _, scope := range token.Scopes {
		switch {
		case scopePrefix(scope, "meta.embedded"), scopePrefix(scope, "meta.template.expression"):
			ignored = ""
		case scopePrefix(scope, "comment"):
			ignored = "comment"
		case scopePrefix(scope, "string.regexp"):
			ignored = "string.regexp"
		case scopePrefix(scope, "string"), scopePrefix(scope, "constant.character"), scopePrefix(scope, "markup.raw"), scopePrefix(scope, "markup.inline.raw"):
			ignored = "string"
		}
	}
	if ignored != "" {
		return ignored
	}
	category := token.Category()
	if category == textmate.TokenCategoryRegexp {
		return "string.regexp"
	}
	if category == textmate.TokenCategoryHeading {
		return "markup.heading"
	}
	if category == textmate.TokenCategoryBold {
		return "markup.bold"
	}
	if category == textmate.TokenCategoryItalic {
		return "markup.italic"
	}
	if category == textmate.TokenCategoryInvalid {
		return "error"
	}
	return category.String()
}

func scopePrefix(scope, prefix string) bool {
	return scope == prefix || strings.HasPrefix(scope, prefix+".")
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
	previous := len(p.tokens)
	p.tokens = p.tokens[:0]
	for _, capture := range captures {
		key := tokenKey{capture.Capture, capture.Scopes}
		style, ok := p.palette[key]
		if !ok {
			scopes := strings.Fields(capture.Scopes)
			if root := definitions.SourceScopes[language]; root != "" && len(scopes) > 0 {
				scopes[0] = root
			}
			// Explicit user category overrides remain useful with native TextMate scopes.
			scope := definitions.Scope(capture.Capture)
			if scope != "" && (len(scopes) == 0 || scope != DefaultDefinitions().Scope(capture.Capture)) {
				root := definitions.SourceScopes[language]
				if root == "" {
					root = "source." + language
				}
				if len(scopes) == 0 {
					scopes = append(scopes, root)
				}
				scopes = append(scopes, scope+"."+strings.TrimPrefix(root, "source."))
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
