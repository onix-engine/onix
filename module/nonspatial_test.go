package module

import (
	"errors"
	"io"
	"testing"

	"github.com/onix-engine/onix/scene"
)

func TestNonspatialModuleOwnsLogicWithoutEntities(t *testing.T) {
	compiled, source := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"parent","mod":"panel","placement":{"position":[20,30]},"children":[
			{"id":"logic","mod":"logic","slots":{"score":8},"children":[
			{"id":"child","mod":"panel","placement":{"position":[3,4]}}]}]}],
			"connections":[{"from":"logic.State","to":"child.Score"}]}`,
		"panel/mod.json":  `{"behavior":"Panel","components":{"size":[10,15]}}`,
		"panel/mod.go":    "",
		"logic/mod.json":  `{"behavior":"Logic","space":"none","resources":{"rules":{"kind":"data","path":"rules.txt"}},"slots":{"score":{"type":"int"}}}`,
		"logic/rules.txt": "scoring",
		"logic/mod.go":    "",
	})
	var last, updates, destroys int
	registry := Registry{}
	must(t, registry.RegisterMod("panel", func() Signal { return Signal{} }, Lifecycle[Signal]{
		Ports: func(p *Ports, _ *Signal) {
			p.In("Score", func(c *Context, value int) error {
				if c.Name() != "child" {
					return ErrOwnership
				}
				last = value
				return nil
			})
		},
	}))
	must(t, registry.RegisterMod("logic", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) { p.State("State", &m.state) },
		Install: func(c *Context, m *portProbe) error {
			if c.Root() != (Entity{}) || c.placement != 0 || c.Content() != nil {
				t.Fatal("logic acquired spatial content")
			}
			if _, err := c.Spawn(Entity{}); !errors.Is(err, ErrOwnership) {
				t.Fatalf("logic spawn returned %v", err)
			}
			file, err := c.OpenResource("rules")
			if err != nil {
				return err
			}
			data, err := io.ReadAll(file)
			if err != nil || string(data) != "scoring" {
				t.Fatalf("private resource: %q %v", data, err)
			}
			return file.Close()
		},
		Update: func(c *Context, m *portProbe, _ Tick) error {
			updates++
			score, err := c.Slot("score")
			if err != nil {
				return err
			}
			value, err := score.Read[int64]()
			if err != nil {
				return err
			}
			return m.state.Set(int(value))
		},
		Destroy: func(*Context, *portProbe) error { destroys++; return nil },
	}))
	r := newFixture(t, compiled, registry, Options{Source: source})
	s, err := r.Manager().Preload(ScenePreloadRequest{Scene: "main.json"})
	must(t, err)
	if r.world.EntityCount() != 6 || len(s.modules[1].ownedEntities) != 0 || updates != 0 {
		t.Fatal("preload allocated hidden entities or ran logic", r.world.EntityCount(), updates)
	}
	_, err = r.Manager().StartEntry()
	must(t, err)
	parent, logic, child := &s.modules[0], &s.modules[1], &s.modules[2]
	if p, _ := r.world.Get[scene.Parent](child.placement); p.Entity != parent.placement {
		t.Fatal("child did not skip its nonspatial parent")
	}
	if transform, ok := child.Get[scene.UIGlobalTransform](child.Root()); !ok || transform.Matrix[12] != 23 || transform.Matrix[13] != 34 {
		t.Fatalf("child world placement = %+v", transform)
	}
	if size, ok := child.Get[scene.Size2D](child.Root()); !ok || size.Width != 10 || size.Height != 15 {
		t.Fatalf("preloaded content was misaligned: %+v", size)
	}
	must(t, r.Update(.016))
	if last != 8 || updates != 1 {
		t.Fatal("state or data slot not active", last, updates)
	}
	must(t, logic.Dispose())
	must(t, r.Update(.016))
	if !parent.Alive() || child.Alive() || updates != 1 || destroys != 1 || r.world.EntityCount() != 4 || r.contentResources["logic"] != nil {
		t.Fatal("logic disposal lost the lifetime subtree or leaked resources")
	}
}
