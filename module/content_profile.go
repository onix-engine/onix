package module

import (
	"errors"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/uifeatures"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/scene/render3d"
	"github.com/onix-engine/onix/ui"
	"github.com/onix-engine/onix/ui/html"
)

// ContentProfile selects component construction and its entire lifecycle at
// compile time. It must cover both authored content and content created by code.
type ContentProfile interface {
	contentSupport() contentSupport
}

type contentSupport struct {
	collision2D      *collisionBridge
	collision3D      *collisionBridge
	registerText     func(*ecs.World)
	registerMaterial func(*ecs.World)
	bindAnimation    func(*Context, ecs.Entity) error
	append           func(*project.Resources, *ecs.Bundle, project.ModComponents) error
	syncHTML         func(*ecs.World) error
	layout           func(*ecs.World) error
	deform           func(*ecs.World) error
	release          func(*ecs.World, ecs.Entity)
	controlID        func(*ecs.World, ecs.Entity) string
	queueUploads     func(*graphics.UploadQueue, *ecs.World, ecs.Entity)
	features         project.ModContentFeatures
}

// BaseContent constructs dimensions and supports pointer input and 2D uploads.
type BaseContent struct{}

func (BaseContent) contentSupport() contentSupport {
	return contentSupport{append: func(r *project.Resources, b *ecs.Bundle, c project.ModComponents) error {
		r.AppendModContentSize(b, c)
		return nil
	}, queueUploads: project.Queue2DEntityUploads}
}

// Selected2D uses one generated writer for the project's authored 2D families.
type Selected2D[W interface {
	Content2D() (project.ModContentFeatures, ContentWriter)
}] struct{}

type ContentWriter func(*project.Resources, *ecs.Bundle, project.ModComponents) error

func (Selected2D[W]) contentSupport() contentSupport {
	var writer W
	features, appendContent := writer.Content2D()
	return contentSupport{features: features, append: appendContent, queueUploads: project.Queue2DEntityUploads}.with2D()
}

// Keep the material reader and glyph layout out of profiles without 2D content.
func (s contentSupport) with2D() contentSupport {
	if s.features&project.ModContentText != 0 {
		s.registerText = scene.RegisterTextLayout2D
	}
	if s.features&project.ModContentMaterial != 0 {
		s.registerMaterial = registerModMaterial2D
	}
	return s
}

func registerModMaterial2D(world *ecs.World) {
	scene.RenderWorldFor(world).RegisterMaterial2D[project.ModMaterial2D]()
}

// Render2D supports sprites, text, cameras, materials and pointer input.
type Render2D struct{}

// FullContent supports every authored component, including HTML and 3D.
type FullContent struct{}

func (Render2D) contentSupport() contentSupport {
	return contentSupport{features: project.ModContent2D, append: (*project.Resources).AppendModContent2D, queueUploads: project.Queue2DEntityUploads}.with2D()
}

func (FullContent) contentSupport() contentSupport {
	return contentSupport{
		features: project.ModContentAll, append: (*project.Resources).AppendModContent,
		collision2D: &collisionBridge2D, collision3D: &collisionBridge3D, bindAnimation: (*Context).bindAnimation,
		syncHTML: ui.SyncHTML, layout: ui.UpdateLayout,
		deform:  func(world *ecs.World) error { return render3d.UpdateDeformationsSystem("").Run(world) },
		release: html.Release,
		controlID: func(world *ecs.World, entity ecs.Entity) string {
			control, _ := world.Get[html.Control](entity)
			return control.ID
		},
		queueUploads: project.QueueEntityUploads,
	}.with2D()
}

func (r *Runtime) releaseContent(entity ecs.Entity) {
	if r.content.release != nil {
		r.content.release(r.world, entity)
	}
}

// WithContent adds one statically selected capability. The runtime and node
// traversal remain shared; writers append into the same destination bundle.
type WithContent[P ContentProfile, F ContentFeature] struct{}
type ContentFeature interface{ contentFeature() contentSupport }

func (WithContent[P, F]) contentSupport() contentSupport {
	var p P
	var f F
	return p.contentSupport().with(f.contentFeature())
}

func (base contentSupport) with(extra contentSupport) contentSupport {
	if base.features&extra.features == extra.features {
		return base
	}
	before, after := base.append, extra.append
	// Mesh-backed colliders consume the render writer's mesh in this bundle,
	// including when a host composes Physics3DContent first.
	if extra.features == project.ModContentRender3D {
		before, after = after, before
	}
	base.append = func(r *project.Resources, b *ecs.Bundle, c project.ModComponents) error {
		if err := before(r, b, c); err != nil {
			return err
		}
		return after(r, b, c)
	}
	base.features |= extra.features
	if extra.collision2D != nil {
		base.collision2D = extra.collision2D
	}
	if extra.collision3D != nil {
		base.collision3D = extra.collision3D
	}
	if extra.bindAnimation != nil {
		base.bindAnimation = extra.bindAnimation
	}
	if extra.registerText != nil {
		base.registerText = extra.registerText
	}
	if extra.syncHTML != nil {
		base.syncHTML = extra.syncHTML
	}
	if extra.layout != nil {
		base.layout = extra.layout
	}
	if extra.deform != nil {
		base.deform = extra.deform
	}
	if extra.release != nil {
		base.release = extra.release
	}
	if extra.controlID != nil {
		base.controlID = extra.controlID
	}
	if extra.queueUploads != nil {
		first, second := base.queueUploads, extra.queueUploads
		base.queueUploads = func(q *graphics.UploadQueue, w *ecs.World, e ecs.Entity) { first(q, w, e); second(q, w, e) }
	}
	return base
}

func (s contentSupport) appendTo(r *project.Resources, b *ecs.Bundle, c project.ModComponents) error {
	if c.ContentFeatures()&^s.features != 0 {
		return errors.New("module component requires an additional content profile capability")
	}
	return s.append(r, b, c)
}
func (s contentSupport) build(r *project.Resources, c project.ModComponents) (ecs.Bundle, error) {
	b := ecs.NewBundle(16)
	if err := s.appendTo(r, &b, c); err != nil {
		return ecs.Bundle{}, err
	}
	return b, nil
}

type AnimationsContent struct{}

func (AnimationsContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentAnimations, append: (*project.Resources).AppendModContentAnimation, bindAnimation: (*Context).bindAnimation}
}

type LayoutContent struct{}

func (LayoutContent) contentFeature() contentSupport {
	if !uifeatures.NativeLayout {
		return contentSupport{}
	}
	return contentSupport{features: project.ModContentLayout, append: (*project.Resources).AppendModContentLayout, layout: ui.UpdateLayout}
}

type TrailsContent struct{}

func (TrailsContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentTrail, append: (*project.Resources).AppendModContentTrail}
}

type HTMLContent struct{}

func (HTMLContent) contentFeature() contentSupport {
	s := contentSupport{
		features: project.ModContentHTML, registerText: scene.RegisterTextLayout2D,
		append: (*project.Resources).AppendModContentHTML, syncHTML: ui.SyncHTML, release: html.Release,
		controlID: func(w *ecs.World, e ecs.Entity) string { c, _ := w.Get[html.Control](e); return c.ID },
	}
	if uifeatures.NativeLayout {
		s.layout = ui.UpdateLayout
	}
	return s
}

type ParticlesContent struct{}

func (ParticlesContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentParticles, append: (*project.Resources).AppendModContentParticles, queueUploads: project.QueueParticlesEntityUploads}
}

type TilemapsContent struct{}

func (TilemapsContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentTilemaps, append: (*project.Resources).AppendModContentTilemaps, queueUploads: project.QueueTilemapsEntityUploads}
}

type Rigby2DContent struct{}

func (Rigby2DContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentRigby2D, append: (*project.Resources).AppendModContentRigby2D, queueUploads: project.QueueRigby2DEntityUploads}
}

type Render3DContent struct{}

func (Render3DContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentRender3D, append: (*project.Resources).AppendModContentRender3D, deform: func(w *ecs.World) error { return render3d.UpdateDeformationsSystem("").Run(w) }, queueUploads: project.QueueSpatialEntityUploads}
}

type Physics2DContent struct{}

func (Physics2DContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentPhysics2D, append: (*project.Resources).AppendModContentPhysics2D, collision2D: &collisionBridge2D}
}

type Physics3DContent struct{}

func (Physics3DContent) contentFeature() contentSupport {
	return contentSupport{features: project.ModContentPhysics3D, append: (*project.Resources).AppendModContentPhysics3D, collision3D: &collisionBridge3D}
}
