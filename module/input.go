package module

import (
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

// Input removes raw cross-module ECS identities from the engine input event.
type Input struct {
	Target   Entity
	Element  string
	HTMLID   string
	HTMLKind htmlui.EventKind
	Value    string
	Event    scene.InputEvent
}

// Source returns the instance owning this input target, or an empty name for
// untargeted input such as keyboard events.
func (i Input) Source() string { return i.Target.owner.Name() }

func (r *Runtime) HandleInput(event scene.InputEvent) error {
	if err := r.checkStep(); err != nil {
		return err
	}
	if event.Entity == 0 {
		if event.Kind.Mask() == 0 || event.Kind.IsPointer() {
			return nil
		}
		if r.manager.active == nil {
			return r.flushStructural()
		}
		event.Path = nil
		return r.deliverInput(&r.manager.active.context, Input{Event: event})
	}
	c := r.entityContext(event.Entity)
	if !c.Active() || !scene.IsInteractive(r.world, event.Entity) {
		return nil
	}
	target := Entity{c, event.Entity}
	htmlID := ""
	if r.content.controlID != nil {
		htmlID = r.content.controlID(r.world, event.Entity)
	}
	event.Entity = 0
	event.Path = nil
	element := ""
	if name, ok := r.world.Get[scene.Name](target.entity); ok {
		element = name.Value
	}
	return r.deliverInput(c, Input{Event: event, Target: target, Element: element, HTMLID: htmlID})
}

// Explicit input connections own the synchronous input stream. A scene
// without them can route input dynamically in OnMessage.
func (r *Runtime) deliverInput(source *Context, value Input) error {
	r.busy = true
	var err error
	if len(source.scene.inputs) != 0 {
		err = source.scene.inputs.send(value)
	} else if source.scene.context.message != nil {
		if r.inputStore == nil {
			r.inputStore = &store[Input]{values: [4][]Input{make([]Input, 1)}}
		}
		r.inputStore.values[0][0] = value
		err = envelope{kind: notificationEvent, source: source, target: &source.scene.context, store: r.inputStore, topic: InputTopic}.deliver(nil)
		r.inputStore.values[0][0] = Input{}
	}
	r.busy = false
	return joinError(err, r.flushStructural())
}
