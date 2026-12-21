package text

import (
	"bytes"
	"image"
	"runtime"
	"testing"
	"unsafe"

	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/mgl32"
)

func memoryTestFont(t *testing.T) *Font {
	t.Helper()
	face, err := font.Load("../testdata/fonts/Noto_Sans_SC/static/NotoSansSC-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	value := NewFont(face)
	t.Cleanup(func() {
		if err := value.Dispose(); err != nil {
			t.Fatal(err)
		}
	})
	return value
}

func TestReleaseGlyphCachesRecreatesAtlases(t *testing.T) {
	value := memoryTestFont(t)
	italic := value.Italic()
	first, slanted := value.GlyphCache(16, 72), italic.GlyphCache(16, 72)
	plainTexture := first.Glyph('A').page.texture
	italicTexture := slanted.Glyph('A').page.texture
	for range 2 {
		if err := value.ReleaseGlyphCaches(); err != nil {
			t.Fatal(err)
		}
		if plainTexture.Valid() || italicTexture.Valid() || first.AtlasCount() != 0 || slanted.AtlasCount() != 0 {
			t.Fatal("window teardown retained an atlas")
		}
	}
	if value.Italic() != italic || value.GlyphCache(16, 72) == first || italic.GlyphCache(16, 72) == slanted {
		t.Fatal("release replaced the font or reused a disposed cache")
	}
	for _, f := range []*Font{value, italic} {
		if glyph := f.GlyphCache(16, 72).Glyph('A'); !glyph.Visible() || !glyph.page.texture.Valid() {
			t.Fatal("could not rasterize after releasing glyph caches")
		}
	}
}

func TestFontSizeCacheBudgetPreservesLiveLayouts(t *testing.T) {
	value := memoryTestFont(t)
	first := value.GlyphCache(16, 72)
	glyph := first.Glyph('A')
	for size := 1; size < glyphSizeCacheLimit; size++ {
		value.GlyphCache(float64(100+size), 72)
	}
	hot := value.GlyphCache(101, 72)
	value.GlyphCache(200, 72)
	if len(value.caches) != glyphSizeCacheLimit || value.caches[glyphCacheKey{16, 72}] != nil || value.GlyphCache(101, 72) != hot {
		t.Fatal("size cache did not evict the least recently used entry")
	}
	if first.Glyph('A') != glyph || !glyph.page.texture.Valid() {
		t.Fatal("size eviction invalidated an existing layout")
	}
	if value.GlyphCache(16, 72) == first {
		t.Fatal("evicted size remained in the font cache")
	}
	if allocs := testing.AllocsPerRun(100, func() { value.GlyphCache(16, 72) }); allocs != 0 {
		t.Fatalf("warm size lookup allocated %g times", allocs)
	}
}

func TestGlyphRecordBudgetIncludesPhasesAndOutlines(t *testing.T) {
	cache := NewGlyphCache(nil, 0, 0)
	t.Cleanup(func() { _ = cache.Dispose() })
	for character := rune(0); character < glyphCacheEntryLimit*2; character++ {
		if glyph := cache.Glyph(character); glyph.Rune != character {
			t.Fatal("base glyph resolved another slot's record")
		}
		if glyph := cache.GlyphGrayAt(character, 1, 0, font.LCDColor(character&511)); glyph.Rune != character {
			t.Fatal("phased glyph resolved another slot's record")
		}
		if glyph := cache.OutlineGlyph(character, 1); glyph.Rune != character {
			t.Fatal("outline glyph resolved another slot's record")
		}
		entries := len(cache.glyphs) + len(cache.phasedGlyphs) + len(cache.outlinedGlyphs)
		if entries > glyphCacheEntryLimit || entries != cache.entries {
			t.Fatalf("glyph records = %d (tracked %d), limit %d", entries, cache.entries, glyphCacheEntryLimit)
		}
	}
	occupied := [glyphCacheEntryLimit]bool{}
	check := func(slot uint16, kind uint8, character rune) {
		t.Helper()
		record := cache.clock[slot]
		if occupied[slot] || record.key.kind != kind || record.key.phase.character != character || record.value.metrics.Rune != character {
			t.Fatal("clock record disagrees with its map index")
		}
		occupied[slot] = true
	}
	for character, slot := range cache.glyphs {
		check(slot, 0, character)
	}
	for key, slot := range cache.phasedGlyphs {
		check(slot, 1, key.character)
	}
	for key, slot := range cache.outlinedGlyphs {
		check(slot, 2, key.rune)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		cache.Glyph(glyphCacheEntryLimit*2 - 1)
		cache.GlyphGrayAt(glyphCacheEntryLimit*2-1, 1, 0, 511)
		cache.OutlineGlyph(glyphCacheEntryLimit*2-1, 1)
	}); allocs != 0 {
		t.Fatalf("warm bounded glyph lookup allocated %g times", allocs)
	}
}

func TestGlyphStorageStaysCompact(t *testing.T) {
	if glyph, record := unsafe.Sizeof(Glyph{}), unsafe.Sizeof(glyphRecord{}); glyph > 48 || record > 80 {
		t.Fatalf("glyph/clock record sizes = %d/%d, want at most 48/80 bytes", glyph, record)
	}
}

func TestGlyphClockEvictsColdRecordsWithoutClearingHotEntries(t *testing.T) {
	cache := NewGlyphCache(nil, 0, 0)
	t.Cleanup(func() { _ = cache.Dispose() })
	for i := rune(0); i < glyphCacheEntryLimit; i++ {
		cache.Glyph(i)
	}
	cache.Glyph(glyphCacheEntryLimit)
	if len(cache.glyphs) != glyphCacheEntryLimit {
		t.Fatal("overflow cleared the cache")
	}
	for i := rune(1); i <= 128; i++ {
		cache.Glyph(1)
		cache.Glyph(glyphCacheEntryLimit + i)
		if _, ok := cache.glyphs[1]; !ok {
			t.Fatal("hot glyph was evicted before cold entries")
		}
	}
	if n := testing.AllocsPerRun(100, func() { cache.Glyph(1) }); n != 0 {
		t.Fatalf("hot lookup allocated %g", n)
	}
}

func TestGlyphAtlasReclamationBudget(t *testing.T) {
	cache := NewGlyphCache(nil, 0, 0)
	t.Cleanup(func() { _ = cache.Dispose() })
	cache.pool.byteLimit = defaultGlyphAtlasSize * defaultGlyphAtlasSize
	bitmap := image.NewAlpha(image.Rect(0, 0, 300, 300))
	for range 40 {
		cache.allocate(bitmap)
	}
	cache.FlushUploads()
	runtime.GC()
	before := cache.pool.pages
	cache.FlushUploads()
	if released := before - cache.pool.pages; released > 8 {
		t.Fatalf("one sweep released %d pages", released)
	}
	for range 10 {
		cache.FlushUploads()
	}
	if cache.pool.pages != 1 {
		t.Fatalf("incremental sweep retained %d pages", cache.pool.pages)
	}
}

func fillMemoryTestPages(cache *GlyphCache) {
	bitmap := image.NewAlpha(image.Rect(0, 0, 300, 300))
	for range 3 {
		cache.allocate(bitmap)
	}
}

func TestGlyphAtlasBudgetPreservesPinnedPages(t *testing.T) {
	value := memoryTestFont(t)
	cache := value.GlyphCache(16, 72)
	cache.pool.byteLimit = defaultGlyphAtlasSize * defaultGlyphAtlasSize
	glyph := cache.Glyph('A')
	texture := glyph.page.texture
	fillMemoryTestPages(cache)
	if glyph.page.cached || cache.pool.cachedBytes > cache.pool.byteLimit {
		t.Fatal("cold atlas page was not removed from the cache budget")
	}
	runtime.GC()
	cache.FlushUploads()
	if got, ok := cache.Atlas(glyph.Atlas); !ok || got != texture || !got.Valid() || cache.Glyph('A') != glyph {
		t.Fatal("cache eviction invalidated a glyph still owned by text")
	}
	runtime.KeepAlive(glyph)
}

func TestGlyphAtlasReclaimsColdPagesAndRegeneratesGlyphs(t *testing.T) {
	value := memoryTestFont(t)
	cache := value.GlyphCache(16, 72)
	cache.pool.byteLimit = defaultGlyphAtlasSize * defaultGlyphAtlasSize
	original, texture := func() (Glyph, *graphics.Texture) {
		glyph := cache.Glyph('A')
		return cache.clock[cache.glyphs['A']].value.glyph(), glyph.page.texture
	}()
	bitmap, err := value.RasterizeGlyph(value.GlyphIndex('A'), 16)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte(nil), glyphBitmap(bitmap.Image, image.Point{}, bitmap.Image.Bounds()).Pix...)
	fillMemoryTestPages(cache)
	runtime.GC()
	cache.FlushUploads()
	if texture.Valid() || cache.pool.pages != 1 {
		t.Fatalf("cold pages retained resources: valid=%v pages=%d", texture.Valid(), cache.pool.pages)
	}
	glyph := cache.Glyph('A')
	if glyph.Width != original.Width || glyph.Height != original.Height || glyph.OffsetX != original.OffsetX || glyph.OffsetY != original.OffsetY || glyph.Advance != original.Advance {
		t.Fatal("regenerated glyph changed layout geometry")
	}
	updates := glyph.page.pending
	if len(updates) == 0 || !bytes.Equal(updates[len(updates)-1].Pixels, want) {
		t.Fatal("regenerated glyph bitmap differs from the original")
	}
	page, _, _ := cache.allocate(image.NewAlpha(image.Rect(0, 0, 300, 300)))
	if page.index >= 3 || len(cache.pool.atlases) > 3 {
		t.Fatal("reclaimed atlas slots were not reused")
	}
}

func TestGlyphAtlasLifetimeIncludesPendingCanvasDraws(t *testing.T) {
	driver := &glyphUploadDriver{}
	device := rendertest.Activate(t, driver)
	value := memoryTestFont(t)
	cache := value.GlyphCache(16, 72)
	cache.pool.byteLimit = defaultGlyphAtlasSize * defaultGlyphAtlasSize
	canvas := graphics.NewCanvas2D(device, 100, 100)
	texture := func() *graphics.Texture {
		glyph := cache.Glyph('A')
		cache.FlushUploads()
		glyph.page.texture.RenderHandleFor(device)
		canvas.BindTexture(glyph.page.texture)
		canvas.DrawTintedMatrices(mgl32.Ident4(), mgl32.Ident3(), graphics.White, 1, [4][4]float32{})
		glyph.KeepAlive(canvas)
		return glyph.page.texture
	}()
	fillMemoryTestPages(cache)
	runtime.GC()
	cache.FlushUploads()
	if !texture.Valid() || driver.destroyCalls != 0 {
		t.Fatal("queued sprite lost its atlas before submission")
	}
	if err := canvas.FinishFrame(); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	cache.FlushUploads()
	if texture.Valid() || driver.destroyCalls != 1 {
		t.Fatal("submitted sprite still pinned its cold atlas")
	}
}

func TestGlyphAtlasBudgetCountsLCDChannelsAndOversizedPages(t *testing.T) {
	cache := NewGlyphCache(nil, 0, 0)
	t.Cleanup(func() { _ = cache.Dispose() })
	cache.pool.byteLimit = 4 * defaultGlyphAtlasSize * defaultGlyphAtlasSize
	gray, _, _ := cache.allocate(image.NewAlpha(image.Rect(0, 0, 300, 300)))
	lcd, _, _ := cache.allocateFormat(image.NewRGBA(image.Rect(0, 0, 300, 300)), true)
	if gray.cached || !lcd.cached || cache.pool.cachedBytes != cache.pool.byteLimit {
		t.Fatal("LCD atlas bytes were not counted at four bytes per pixel")
	}
	large, _, _ := cache.allocate(image.NewAlpha(image.Rect(0, 0, 1100, 1)))
	if large.cached || !lcd.cached || cache.pool.cachedBytes != cache.pool.byteLimit || !large.texture.Valid() {
		t.Fatal("oversized atlas was cached or lost its returned page")
	}
	runtime.KeepAlive(gray)
	runtime.KeepAlive(lcd)
	runtime.KeepAlive(large)
}

func TestGlyphReferencesShareDescriptorsAndSurviveSlotEviction(t *testing.T) {
	value := memoryTestFont(t)
	cache := value.GlyphCache(16, 72)
	glyph, ref := cache.GlyphWithReference('A')
	outline := cache.OutlineWithReference('A', 1)
	if ref.Glyph() != glyph || outline.Glyph() != cache.OutlineGlyph('A', 1) {
		t.Fatal("shared descriptors changed raster metrics")
	}
	if n := testing.AllocsPerRun(100, func() {
		g, next := cache.GlyphWithReference('A')
		if next != ref || g != glyph || cache.OutlineWithReference('A', 1) != outline {
			t.Fatal("a live glyph descriptor was duplicated")
		}
	}); n != 0 {
		t.Fatalf("warm glyph references allocated %g times", n)
	}
	for r := rune(1000); r < 1000+glyphCacheEntryLimit*2; r++ {
		cache.storeGlyph(phasedGlyphKey{character: r}, Glyph{Rune: r})
	}
	if _, exists := cache.glyphs['A']; exists {
		t.Fatal("fixture did not evict the original cache slot")
	}
	if ref.Glyph() != glyph || outline.Glyph().Rune != 'A' || !outline.Glyph().Visible() {
		t.Fatal("slot reuse mutated a live layout descriptor")
	}
}

func TestGlyphReferenceRetainsOnlyLiveAtlasPages(t *testing.T) {
	value := memoryTestFont(t)
	cache := value.GlyphCache(16, 72)
	cache.pool.byteLimit = defaultGlyphAtlasSize * defaultGlyphAtlasSize
	_, ref := cache.GlyphWithReference('A')
	texture := ref.Glyph().page.texture
	fillMemoryTestPages(cache)
	runtime.GC()
	cache.FlushUploads()
	if !texture.Valid() || ref.Glyph().page.cached {
		t.Fatal("eviction invalidated a page owned by a live descriptor")
	}
	runtime.KeepAlive(ref)
	ref = GlyphRef{}
	runtime.GC()
	cache.FlushUploads()
	if texture.Valid() {
		t.Fatal("weak descriptor cache pinned a retired atlas page")
	}
}
