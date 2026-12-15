package scene

import (
	"errors"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/render"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	"github.com/onix-engine/onix/text"
)

func TestRegisteredTextLayoutPreparesGlyphsAndResolvesSize(t *testing.T) {
	for _, register := range []func(*ecs.World){RegisterTextLayout2D, RegisterTextRenderer2D} {
		w := ecs.NewWorld()
		register(w)
		text := NewText2D("AV")
		text.Font = notosanssc.NotoSansSCRegular
		spawner := w.NewSpawner1[Text2D]()
		entity := spawner.Spawn(text)
		var b uiTransformBindings
		b.bind(w)
		size := b.baseSize(w.Row(entity))
		if size[0] <= 0 || size[1] <= 0 {
			t.Fatal("missing intrinsic text size", size)
		}
		PrepareEntityText2D(w, entity)
		if len(w.GetRef[Text2D](entity).glyphs) != 2 {
			t.Fatal("missing glyphs after preparation")
		}
		if allocs := testing.AllocsPerRun(100, func() {
			PrepareEntityText2D(w, entity)
			if b.baseSize(w.Row(entity)) != size {
				t.Fatal("unstable text size")
			}
		}); allocs != 0 {
			t.Fatalf("warm text preparation allocated %g times", allocs)
		}
	}
}

func TestTextPreparationSkipsUnregisteredAndWarmWrites(t *testing.T) {
	w := ecs.NewWorld()
	spawner := w.NewSpawner1[Text2D]()
	text := NewText2D("ABC")
	text.Font = notosanssc.NotoSansSCRegular
	entity := spawner.Spawn(text)
	checkUnchanged := func() {
		t.Helper()
		before := componentValueVersion[Text2D](w)
		PrepareEntityText2D(w, entity)
		if before != componentValueVersion[Text2D](w) {
			t.Fatal("idle preparation marked text changed")
		}
	}
	checkUnchanged()
	RegisterTextLayout2D(w)
	PrepareEntityText2D(w, entity)
	checkUnchanged()
	w.GetMut[Text2D](entity).SetValue("AB")
	PrepareEntityText2D(w, entity)
	if got := len(w.GetRef[Text2D](entity).glyphs); got != 2 {
		t.Fatalf("glyph count after edit = %d", got)
	}
	checkUnchanged()
}

func TestMaterialUploads2DUseShaderOverrideWithoutInstallingRenderer(t *testing.T) {
	w := ecs.NewWorld()
	override := new(graphics.Material2DShader)
	spawner := w.NewSpawner2[Shader[graphics.Material2DShader], MeshMaterial2D[customMaterial2DTest]]()
	entity := spawner.Spawn(Shader[graphics.Material2DShader]{Program: override}, MeshMaterial2D[customMaterial2DTest]{Material: &customMaterial2DTest{shader: new(graphics.Material2DShader)}})
	var q graphics.UploadQueue
	check := func() {
		t.Helper()
		q.Reset()
		QueueMaterial2DUploads(&q, w, entity)
		q.AddMaterial2DShader(override)
		if q.Remaining() != 1 || material2DForEntity(w, entity).Shader != override {
			t.Fatal("upload queue and render material disagree")
		}
	}
	check()
	if _, ok := w.GetResource[*RenderWorld](); ok {
		t.Fatal("preparation installed a renderer")
	}
	RenderWorldFor(w).RegisterMaterial2D[customMaterial2DTest]()
	check()
}

type preparedGlyphDriver struct {
	updateErr error
	canvasTestDriver
	updates int
}

func (d *preparedGlyphDriver) UpdateTextures([]render.TextureUpdate) error {
	d.updates++
	return d.updateErr
}

func TestTextPrewarmRetriesWithoutRebuildingLayout(t *testing.T) {
	driver := &preparedGlyphDriver{}
	device := rendertest.Activate(t, driver)
	w := ecs.NewWorld()
	RegisterTextLayout2D(w)
	label := NewText2D("A")
	face, err := font.Load("../testdata/fonts/Noto_Sans_SC/static/NotoSansSC-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	label.Font = text.NewFont(face)
	defer label.Font.Dispose()
	spawner := w.NewSpawner1[Text2D]()
	entity := spawner.Spawn(label)
	if err := PrepareEntityText2D(w, entity); err != nil {
		t.Fatal(err)
	}
	var queue graphics.UploadQueue
	w.GetRef[Text2D](entity).QueueUploads(&queue)
	if ready, err := queue.Advance(device, graphics.UploadBudget{}); !ready || err != nil || driver.nextID != 1 {
		t.Fatalf("initial atlas upload: ready=%v err=%v", ready, err)
	}
	w.GetMut[Text2D](entity).SetValue("AB")
	driver.updateErr = errors.New("glyph update failed")
	if err := PrepareEntityText2D(w, entity); !errors.Is(err, driver.updateErr) {
		t.Fatalf("preparation error = %v", err)
	}
	version := componentValueVersion[Text2D](w)
	driver.updateErr = nil
	for range 2 {
		if err := PrepareEntityText2D(w, entity); err != nil {
			t.Fatal(err)
		}
	}
	if driver.updates != 2 || version != componentValueVersion[Text2D](w) {
		t.Fatalf("expected a single retry and stable layout, got %d total updates", driver.updates)
	}
}
