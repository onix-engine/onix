package module

import (
	"github.com/onix-engine/onix/ecs"
	html "github.com/onix-engine/onix/ui/html"
)

// ContentRenderContext is passed by value; Props and State refer to the component.
type ContentRenderContext[P, S any] struct {
	World     *Content
	Props     *P
	State     *S
	Component ecs.Entity
}

type ContentEventContext[P, S any] struct {
	World     *Content
	Pointer   *html.PointerEvent
	Props     *P
	State     *S
	event     *html.ComponentEventContext[P, S]
	Ref       string
	Event     html.Event
	Component ecs.Entity
}

func (c *ContentEventContext[P, S]) UpdateState(update func(*S)) bool {
	return c.event.UpdateState(update)
}
func (c *ContentEventContext[P, S]) PreventDefault()  { c.event.PreventDefault() }
func (c *ContentEventContext[P, S]) StopPropagation() { c.event.StopPropagation() }

type ContentBehavior[P, S any] struct {
	Render      func(ContentRenderContext[P, S], *html.View)
	Unmount     func(*ContentRenderContext[P, S])
	HandleEvent func(*ContentEventContext[P, S])
}

func (c *Content) Define[P, S any](template html.Template, css string, b ContentBehavior[P, S]) (*html.Definition[P, S], error) {
	var behavior html.Behavior[P, S]
	if render := b.Render; render != nil {
		behavior.Render = func(ctx html.RenderContext[P, S], v *html.View) {
			render(ContentRenderContext[P, S]{World: c, Component: ctx.Component, Props: ctx.Props, State: ctx.State}, v)
		}
	}
	if unmount := b.Unmount; unmount != nil {
		behavior.Unmount = func(ctx *html.ComponentContext[P, S]) {
			unmount(&ContentRenderContext[P, S]{World: c, Component: ctx.Component, Props: ctx.Props, State: ctx.State})
		}
	}
	if handle := b.HandleEvent; handle != nil {
		behavior.HandleEvent = func(ctx *html.ComponentEventContext[P, S]) {
			handle(&ContentEventContext[P, S]{World: c, Component: ctx.Component, Ref: ctx.Ref, Event: ctx.Event, Pointer: ctx.Pointer, Props: ctx.Props, State: ctx.State, event: ctx})
		}
	}
	return html.Define(template, css, behavior)
}
