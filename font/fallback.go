package font

import (
	"bytes"
	"cmp"
	"slices"
	"sync"
	"weak"
)

type resolvedGlyph struct {
	face *Face
	id   uint16
}

// Sources share coverage metadata across styles. Parsed faces are weakly held
// here; active glyph resolutions own them until the bounded cache is trimmed.
type fallbackSource struct {
	coverage cmap
	face     weak.Pointer[Face]
	font     SystemFont
	mu       sync.Mutex
	failed   bool
}

func (s *fallbackSource) loadCoverage() cmap {
	backing, err := loadFontFile(s.font.Path)
	if err != nil {
		return nil
	}
	defer backing.close()
	data, err := parseSFNT(backing.data, s.font.Index)
	if err != nil {
		return nil
	}
	table, err := data.table("cmap")
	if err != nil {
		return nil
	}
	// The parsed cmap borrows table bytes after the temporary mapping closes.
	coverage, _ := parseCmap(bytes.Clone(table))
	return coverage
}

func (s *fallbackSource) glyph(r rune) resolvedGlyph {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return resolvedGlyph{}
	}
	face := s.face.Value()
	if face == nil {
		if s.coverage == nil {
			s.coverage = s.loadCoverage()
			s.failed = s.coverage == nil
		}
		if s.failed || s.coverage.GlyphIndex(r) == 0 {
			return resolvedGlyph{}
		}
		var err error
		face, err = s.font.Load()
		s.failed = err != nil
		s.face = weak.Make(face)
	}
	if face == nil || face.Head.UnitsPerEm == 0 {
		return resolvedGlyph{}
	}
	if id := face.GlyphIndex(r); id != 0 {
		return resolvedGlyph{face, id}
	}
	return resolvedGlyph{}
}

type fallbackStyle struct {
	weight int
	italic bool
}

type fallbackSet struct {
	glyphs  map[rune]resolvedGlyph
	sources []*fallbackSource
	order   []rune
	style   fallbackStyle
	head    int
	mu      sync.RWMutex
	once    sync.Once
}

const fallbackGlyphCacheLimit = 4096

var fallbackSources = sync.OnceValue(func() []*fallbackSource {
	fonts, _ := SystemFonts()
	sources := make([]*fallbackSource, len(fonts))
	for i, f := range fonts {
		sources[i] = &fallbackSource{font: f}
	}
	return sources
})

var systemFallbacks = struct {
	styles map[fallbackStyle]*fallbackSet
	sync.Mutex
}{styles: make(map[fallbackStyle]*fallbackSet)}

// UseSystemFallback enables lazy, shared system glyph fallback. Configure the
// face before measuring or rendering it; raw glyph-ID APIs remain face-local.
// Closing this face does not close the shared fallback faces.
func (f *Face) UseSystemFallback() {
	if f == nil || f.fallback != nil {
		return
	}
	style := fallbackStyle{weight: f.weight, italic: f.italic}
	if style.weight == 0 {
		style.weight = 400
	}
	systemFallbacks.Lock()
	defer systemFallbacks.Unlock()
	set := systemFallbacks.styles[style]
	if set == nil {
		set = &fallbackSet{style: style}
		systemFallbacks.styles[style] = set
	}
	f.fallback = set
}

// UseFallback sets a shared face to consult for missing glyphs before system
// fallback. Configure it before measuring or rendering. Pass nil to detach
// the fallback once all layouts have been discarded. The caller owns it.
func (f *Face) UseFallback(face *Face) {
	if f != nil {
		f.glyphFallback = face
		if f.italicVariant != nil {
			f.italicVariant.glyphFallback = face
		}
	}
}

// ResolveGlyph returns both the owning face and its local glyph ID. If every
// candidate is missing the character, it returns this face's .notdef glyph.
// System fallback faces are shared; callers must not modify or close them.
func (f *Face) ResolveGlyph(r rune) (*Face, uint16) {
	id := f.GlyphIndex(r)
	if f == nil || id != 0 {
		return f, id
	}
	if face := f.glyphFallback; face != nil {
		if id := face.GlyphIndex(r); id != 0 {
			if f.italicSource != nil {
				face = face.Italic()
			}
			return face, id
		}
	}
	if f.fallback == nil {
		return f, 0
	}
	g := f.fallback.resolve(r)
	if g.face != nil {
		if f.italicSource != nil {
			return g.face.Italic(), g.id
		}
		return g.face, g.id
	}
	return f, 0
}

func (s *fallbackSet) resolve(r rune) resolvedGlyph {
	s.once.Do(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.sources = slices.Clone(fallbackSources())
		slices.SortStableFunc(s.sources, func(a, b *fallbackSource) int {
			if rank := cmp.Compare(fallbackFamilyRank(a.font.Family), fallbackFamilyRank(b.font.Family)); rank != 0 {
				return rank
			}
			return cmp.Compare(s.style.distance(a.font), s.style.distance(b.font))
		})
	})
	s.mu.RLock()
	g, ok := s.glyphs[r]
	s.mu.RUnlock()
	if ok {
		return g
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if g, ok = s.glyphs[r]; ok {
		return g
	}
	for _, source := range s.sources {
		if g = source.glyph(r); g.face != nil {
			break
		}
	}
	if s.glyphs == nil {
		s.glyphs = make(map[rune]resolvedGlyph)
	}
	// Keep hits and misses in a bounded FIFO; arbitrary unsupported Unicode
	// input must not grow every style's process-wide map indefinitely.
	if len(s.order) < fallbackGlyphCacheLimit {
		s.order = append(s.order, r)
	} else {
		delete(s.glyphs, s.order[s.head])
		s.order[s.head] = r
		s.head = (s.head + 1) % fallbackGlyphCacheLimit
	}
	s.glyphs[r] = g
	return g
}

func (s fallbackStyle) distance(f SystemFont) int {
	distance := max(f.Weight-s.weight, s.weight-f.Weight)
	if f.Italic != s.italic {
		distance += 1000
	}
	return distance
}

func fallbackFamilyRank(family string) int {
	switch family {
	case "Microsoft YaHei UI", "PingFang SC", "Noto Sans CJK SC", "Noto Sans SC":
		return 0
	case "Microsoft YaHei", "Hiragino Sans GB", "WenQuanYi Micro Hei":
		return 1
	case "Segoe UI", "Arial", "Noto Sans":
		return 2
	default:
		return 3
	}
}

// TrimSystemFallbackCaches drops coverage tables, resolutions and raster masks. It
// never closes faces still owned by callers, scaled faces, or live layouts.
func TrimSystemFallbackCaches() {
	systemFallbacks.Lock()
	defer systemFallbacks.Unlock()
	for _, set := range systemFallbacks.styles {
		set.mu.Lock()
		// Missing characters can probe hundreds of installed fonts. Drop
		// their copied coverage tables, including sources with no matches.
		for _, source := range set.sources {
			source.mu.Lock()
			source.coverage = nil
			if face := source.face.Value(); face != nil {
				face.TrimCaches()
			}
			source.mu.Unlock()
		}
		set.glyphs = nil
		set.order, set.head = nil, 0
		set.mu.Unlock()
	}
}
