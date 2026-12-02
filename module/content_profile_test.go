package module

import (
	"strings"
	"testing"

	"github.com/onix-engine/onix/physics"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/scene/render3d"
	"github.com/onix-engine/onix/ui"
)

func TestContentProfilesRejectUnsupportedComponents(t *testing.T) {
	for _, tc := range []struct{ space, components string }{
		{"ui", `"html":{"resource":"page"}`},
		{"ui", `"animation":{"clip":{"duration":1,"sampleRate":60,"floatTracks":[{"binding":{"target":"transform.position.x"},"keyframes":[{"time":0,"value":0},{"time":1,"value":10}]}]}}`},
		{"ui", `"layout":{}`},
		{"world", `"rigidBody2D":{},"collision":{"emit":"hit"}`},
		{"world", `"rigidBody3D":{},"collision":{"emit":"hit"}`},
	} {
		t.Run(tc.components, func(t *testing.T) {
			plan, source := compileFixture(t, map[string]string{
				"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"box"}]}`,
				"box/mod.json":               `{"space":"` + tc.space + `","components":{` + tc.components + `},"resources":{"page":{"kind":"html","path":"page.html"}}}`,
				"box/page.html":              `<button>hello</button>`,
			})
			r := newFixtureWith[Render2D](t, plan, Registry{}, Options{Source: source})
			if _, err := r.Manager().StartEntry(); err == nil || !strings.Contains(err.Error(), "content profile") {
				t.Fatalf("unsupported component was not rejected: %v", err)
			}
			if r.world.EntityCount() != 0 || len(r.contentResources) != 0 {
				t.Fatal("failed mount retained entities or private resources")
			}
		})
	}
}

func TestComposedContentProfilesConstructOnlySelectedCapabilities(t *testing.T) {
	plan, source := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"box"},{"id":"b","mod":"body"}]}`,
		"box/mod.json":               `{"components":{"sprite":{"color":"#ffffff","size":[20,30]},"layout":{}}}`,
		"body/mod.json":              `{"space":"world","components":{"rigidBody2D":{},"circleCollider2D":{"radius":10}}}`,
	})
	type Profile = WithContent[WithContent[WithContent[Render2D, LayoutContent], LayoutContent], Physics2DContent]
	r := newFixtureWith[Profile](t, plan, Registry{}, Options{Source: source})
	s, err := r.Manager().StartEntry()
	must(t, err)
	e := s.modules[0].root
	if !r.world.Has[ui.Layout](e) || !r.world.Has[physics.Collider2D[physics.Circle]](s.modules[1].root) || !r.world.Has[scene.Sprite2D](e) {
		t.Fatal("composed profile lost a selected component")
	}
	if r.content.syncHTML != nil || r.content.deform != nil || r.content.release != nil {
		t.Fatal("unused HTML/3D lifecycle was installed")
	}
	if r.content.collision2D == nil || r.content.collision3D != nil || r.content.bindAnimation != nil {
		t.Fatal("expected only the 2D collision bridge")
	}
	must(t, r.Close())
	if r.world.EntityCount() != 0 {
		t.Fatal("composed profile leaked entities")
	}
}

func TestContentAnimationsProfileSharesClipsAndKeepsPlaybackPrivate(t *testing.T) {
	plan, source := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"box"},{"id":"b","mod":"box"}]}`,
		"box/mod.json":               `{"components":{"sprite":{"color":"#ffffff","size":[20,30]},"animation":{"clip":{"duration":1,"sampleRate":60,"loop":true,"floatTracks":[{"binding":{"target":"transform.position.x"},"keyframes":[{"time":0,"value":0},{"time":1,"value":10}]}]}}}}`,
	})
	r := newFixtureWith[WithContent[Render2D, AnimationsContent]](t, plan, Registry{}, Options{Source: source})
	s, err := r.Manager().StartEntry()
	must(t, err)
	a := r.world.GetMut[scene.Animator](s.modules[0].root)
	b := r.world.GetMut[scene.Animator](s.modules[1].root)
	if a == nil || b == nil || a == b || a.Clip == nil || a.Clip != b.Clip {
		t.Fatal("animation profile did not share only the immutable clip")
	}
	a.Playing = false
	if !b.Playing {
		t.Fatal("animation playback leaked to another instance")
	}
	must(t, r.Close())
	if r.world.EntityCount() != 0 || len(r.contentResources) != 0 {
		t.Fatal("2D content was not released")
	}
}

func TestMeshCollidersReuseGeometryInEitherProfileOrder(t *testing.T) {
	const spec = `{"space":"world","components":{"model":{"id":"crate","mesh":{"primitive":"cube","size":2},"collision":"singleConvex"},"rigidBody3D":{},"convexHullCollider3D":{}}}`
	plan, source := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"body"},{"id":"b","mod":"body"}]}`,
		"body/mod.json":              spec,
	})
	type renderFirst = WithContent[WithContent[BaseContent, Render3DContent], Physics3DContent]
	type physicsFirst = WithContent[WithContent[BaseContent, Physics3DContent], Render3DContent]
	for _, r := range []*Runtime{
		newFixtureWith[renderFirst](t, plan, Registry{}, Options{Source: source}),
		newFixtureWith[physicsFirst](t, plan, Registry{}, Options{Source: source}),
		newFixtureWith[FullContent](t, plan, Registry{}, Options{Source: source}),
	} {
		s, err := r.Manager().Preload(ScenePreloadRequest{Scene: plan.Spec.Entry})
		must(t, err)
		a := r.world.GetRef[physics.ConvexHullCollider3D](s.modules[0].root)
		b := r.world.GetRef[physics.ConvexHullCollider3D](s.modules[1].root)
		if a == nil || b == nil || !a.Shape.Cooked() || &a.Shape.Vertices[0] != &b.Shape.Vertices[0] || !r.world.Has[render3d.Mesh](s.modules[0].root) {
			t.Fatal("preload must build a visible mesh and share its cooked geometry across instances")
		}
	}
}

func TestCollisionFileOnlyNeedsPhysicsProfile(t *testing.T) {
	plan, source := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"body","mod":"body"}]}`,
		"body/mod.json":              `{"space":"world","components":{"model":{"id":"hull","collisionPath":"body.collision.json","collision":"singleConvex"},"rigidBody3D":{},"convexHullCollider3D":{}}}`,
		"body/body.collision.json":   `{"mode":"singleConvex","vertices":[[0,0,0],[1,0,0],[0,1,0],[0,0,1]]}`,
	})
	profile := plan.RuntimeProfile()
	if profile.Content != project.ModContentPhysics3D || len(profile.Systems) != 1 || profile.Systems[0] != project.FeaturePhysics3D {
		t.Fatalf("unexpected collision-only profile %+v", profile)
	}
	r := newFixtureWith[WithContent[BaseContent, Physics3DContent]](t, plan, Registry{}, Options{Source: source})
	s, err := r.Manager().StartEntry()
	must(t, err)
	body := &s.modules[0]
	if !r.world.Has[physics.ConvexHullCollider3D](body.root) || r.world.Has[render3d.Mesh](body.root) || r.content.deform != nil {
		t.Fatal("expected only physics content")
	}
	_, err = body.Content().ModelRig("hull")
	must(t, err)
}
