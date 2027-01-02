package onix

import (
	"slices"
	"testing"

	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/ui/html"
)

func TestHTMLWithoutNativeLayoutOrScroll(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	if err := app.InstallSystems[UIHTML](); err != nil {
		t.Fatal(err)
	}
	order, err := app.Schedule(StageFrameEnd).Order()
	if err != nil || slices.Contains(order, "ui_scroll") || app.uiLayoutPending != nil {
		t.Fatalf("unexpected reduced UI schedule %v, error %v", order, err)
	}
	type profile = module.WithContent[module.WithContent[module.BaseContent, module.LayoutContent], module.HTMLContent]
	if _, err := app.LoadModules[profile](appModuleFixture(t, `{}`), module.Registry{}, module.Options{}); err != nil {
		t.Fatal(err)
	}
	page := html.New(`<div style="display:flex"><div style="width:30px"></div><button id="move" hidden>Move</button></div>`)
	page.Width, page.Height = 200, 100
	pages := app.World.NewSpawner1[html.Surface]()
	owner := pages.Spawn(page)
	sync := func() {
		t.Helper()
		if err := app.runStages([]Stage{StageFrameEnd}); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	button, ok := html.NodeByID(app.World, owner, "move")
	if !ok {
		t.Fatal("missing button")
	}
	button.SetHidden(false)
	sync()
	bounds, ok := button.Bounds()
	if !ok || bounds.X != 30 {
		t.Fatalf("HTML flex positioning lost after update: %+v", bounds)
	}
	entity, ok := html.ControlByID(app.World, owner, "move")
	if !ok || app.World.GetRef[scene.UIGlobalTransform](entity) == nil {
		t.Fatal("new HTML control missed transform synchronization")
	}
}
