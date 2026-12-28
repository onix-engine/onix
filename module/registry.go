// Package module runs the modules defined by compiled scenes.
package module

import (
	"errors"
	"strconv"

	"github.com/onix-engine/onix/project"
)

// Registry contains cold registration only. A Runtime snapshots it at creation.
type Registry struct {
	values map[project.ValueType]any
	mods   map[project.ModID]installer
	scenes map[project.SceneID]installer
}

type installer func(*Context) error

// Lifecycle creates private state for every instance. Install and scene.startup
// run once during loading. Enter/Resume prepare activation before its commit;
// errors preserve the current foreground. Exit/Suspend leave the foreground,
// and Destroy releases the instance. Nil hooks have no schedule cost.
type Lifecycle[T any] struct {
	// Ports binds exported outputs and typed receivers before Install.
	Ports   func(*Ports, *T)
	Install func(*Context, *T) error
	Enter   func(*Context, *T, SceneStartup) error
	Exit    func(*Context, *T) error
	Suspend func(*Context, *T) error
	Resume  func(*Context, *T, SceneStartup) error
	Update  func(*Context, *T, Tick) error
	// FrameUpdate runs once per awake frame before UI synchronization. Unlike
	// fixed Update, it does not keep an on-demand application awake.
	FrameUpdate func(*Context, *T, Tick) error
	OnMessage   func(*Context, *T, Message) error
	Destroy     func(*Context, *T) error
}

func (r *Registry) RegisterMod[T any](id project.ModID, create func() T, hooks Lifecycle[T]) error {
	if r == nil || create == nil {
		return ErrInvalid
	}
	return registerInstaller(&r.mods, id, "module", hooks.installer(create))
}

func (r *Registry) RegisterScene[T any](id project.SceneID, create func() T, hooks Lifecycle[T]) error {
	if r == nil || create == nil {
		return ErrInvalid
	}
	return registerInstaller(&r.scenes, id, "scene", hooks.installer(create))
}

func registerInstaller[ID project.ModID | project.SceneID](entries *map[ID]installer, id ID, kind string, install installer) error {
	if *entries == nil {
		*entries = make(map[ID]installer)
	}
	if _, ok := (*entries)[id]; ok {
		return errors.New(kind + " " + strconv.Quote(string(id)) + " already registered")
	}
	(*entries)[id] = install
	return nil
}

func (hooks Lifecycle[T]) installer(create func() T) installer {
	return func(c *Context) error {
		state := create()
		c.enter = bindEvent(c, &state, hooks.Enter)
		c.exit = bindHook(c, &state, hooks.Exit)
		c.suspend = bindHook(c, &state, hooks.Suspend)
		c.resume = bindEvent(c, &state, hooks.Resume)
		c.destroy = bindHook(c, &state, hooks.Destroy)
		c.update = bindEvent(c, &state, hooks.Update)
		c.frameUpdate = bindEvent(c, &state, hooks.FrameUpdate)
		c.message = bindEvent(c, &state, hooks.OnMessage)
		if hooks.Ports != nil {
			if c.scene.binding == nil {
				c.scene.binding = c.scene.newPorts()
			}
			p := c.scene.binding
			p.owner = c
			hooks.Ports(p, &state)
			p.owner = nil
			if p.err != nil {
				return p.err
			}
		}
		if hooks.Install != nil {
			return hooks.Install(c, &state)
		}
		return nil
	}
}

// Infer S from the state pointer so all behavior types share the same
// binding code. Each closure captures only the hook it invokes.
func bindHook[S any](c *Context, state S, hook func(*Context, S) error) func() error {
	if hook == nil {
		return nil
	}
	return func() error { return hook(c, state) }
}

func bindEvent[S any, V SceneStartup | Tick | Message](c *Context, state S, hook func(*Context, S, V) error) func(V) error {
	if hook == nil {
		return nil
	}
	return func(v V) error { return hook(c, state, v) }
}

// RegisterValue connects a JSON protocol name to a concrete Go type. Decode is
// used only for slot reads, never to encode message payloads.
// Slice/pointer fields in event values are immutable until delivery completes.
func (r *Registry) RegisterValue[T any](name project.ValueType, decode func(project.SlotValue) (T, error)) error {
	if err := r.checkValueName(name); err != nil {
		return err
	}
	if r.values == nil {
		r.values = make(map[project.ValueType]any)
	}
	r.values[name] = decode
	return nil
}

func (r *Registry) checkValueName(name project.ValueType) error {
	if r == nil || name == "" {
		return ErrInvalid
	}
	if name.Reserved() {
		return errors.New("protocol " + strconv.Quote(string(name)) + " is reserved by the engine")
	}
	if _, ok := r.values[name]; ok {
		return errors.New("value " + strconv.Quote(string(name)) + " already registered")
	}
	return nil
}

type Signal struct{}

func (r *Registry) decoder(name project.ValueType) any {
	switch name {
	case project.StringValue:
		return func(v project.SlotValue) (string, error) { return v.String, nil }
	case project.BoolValue:
		return func(v project.SlotValue) (bool, error) { return v.Bool, nil }
	case project.IntValue:
		return func(v project.SlotValue) (int64, error) { return v.Integer, nil }
	case project.NumberValue:
		return func(v project.SlotValue) (float64, error) { return v.Number, nil }
	case project.Vec2Value:
		return func(v project.SlotValue) ([2]float32, error) { return [2]float32(v.Vector[:2]), nil }
	case project.Vec3Value:
		return func(v project.SlotValue) ([3]float32, error) { return [3]float32(v.Vector[:3]), nil }
	case project.ColorValue:
		return func(v project.SlotValue) ([4]float32, error) { return v.Vector, nil }
	}
	return r.values[name]
}
