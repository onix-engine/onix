package module

import (
	"errors"
	"reflect"
	"testing"

	"github.com/onix-engine/onix/scene"
)

type portProbe struct {
	event Out[int]
	state State[int]
}

func testPorts(tb testing.TB, hooks Lifecycle[portProbe], capacity int) (*Runtime, *Scene, *portProbe) {
	tb.Helper()
	compiled, _ := compileFixture(tb, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"mod"},{"id":"b","mod":"mod"},{"id":"off","mod":"mod","enabled":false}],
			"connections":[
				{"from":"$input","to":"a.Input"},
				{"from":"a.Event","to":"b.Handle"},
				{"from":"a.Event","to":"off.Handle"},
				{"from":"a.Event","to":"a.Handle"},
				{"from":"a.State","to":"b.Observe"},
				{"from":"b.State","to":"a.Observe"}
			]}`,
		"mod/mod.json": `{"behavior":"Mod"}`, "mod/mod.go": "",
	})
	registry := Registry{}
	var first *portProbe
	bind := hooks.Ports
	hooks.Ports = func(p *Ports, instance *portProbe) {
		if first == nil {
			first = instance
		}
		p.Out("Event", &instance.event)
		p.State("State", &instance.state)
		p.In("Input", func(*Context, Input) error { return instance.event.Emit(1) })
		bind(p, instance)
	}
	must(tb, registry.RegisterMod("mod", func() portProbe { return portProbe{} }, hooks))
	r := newFixture(tb, compiled, registry, Options{EventCapacity: capacity})
	s, err := r.Manager().StartEntry()
	must(tb, err)
	return r, s, first
}

func TestTypedEventsFanOutOnceAndRespectLifetime(t *testing.T) {
	var calls []string
	r, s, source := testPorts(t, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			p.In("Handle", func(c *Context, n int) error {
				calls = append(calls, c.Name())
				if c.Name() == "a" && n == 1 {
					return m.event.Emit(2)
				}
				return nil
			})
			p.In("Observe", func(*Context, int) error { return nil })
		},
	}, 1)
	must(t, r.HandleInput(scene.InputEvent{Kind: scene.InputEventKeyDown}))
	if len(calls) != 0 || r.Queued() != 1 || !errors.Is(source.event.Emit(3), ErrQueueFull) {
		t.Fatal("fan-out did not use one deferred event")
	}
	must(t, r.Dispatch())
	if !reflect.DeepEqual(calls, []string{"b", "a"}) || r.Queued() != 1 {
		t.Fatal("wrong delivery order or recursive event", calls)
	}
	must(t, s.modules[1].Dispose())
	event := source.event.port.targets[0]
	state := source.state.port.targets[0]
	if s.modules[1].inputs != nil || event.receive != nil || state.receive != nil ||
		event.owner != nil || state.owner != nil || event.next != nil || state.next != nil {
		t.Fatal("disposed receiver retained its behavior")
	}
	must(t, r.Dispatch())
	if !reflect.DeepEqual(calls, []string{"b", "a", "a"}) {
		t.Fatal("disposed or disabled target received event", calls)
	}
	must(t, source.event.Emit(3))
	must(t, s.modules[0].Dispose())
	must(t, r.Dispatch())
	if len(calls) != 3 || !errors.Is(source.event.Emit(4), ErrDisposed) || !errors.Is(source.state.Set(7), ErrDisposed) {
		t.Fatal("stale publisher still active")
	}
}

func TestTypedStateCoalescesAndRejectsFeedback(t *testing.T) {
	var got []int
	r, _, source := testPorts(t, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			p.In("Handle", func(_ *Context, n int) error {
				if err := m.state.Set(n); err != nil {
					return err
				}
				return m.state.Set(n + 1)
			})
			p.In("Observe", func(_ *Context, n int) error {
				got = append(got, n)
				if n >= 10 {
					return m.state.Set(n + 1)
				}
				return nil
			})
		},
		Install: func(c *Context, m *portProbe) error {
			if c.Name() == "a" {
				return m.state.Set(0)
			}
			return nil
		},
	}, 1)
	if !reflect.DeepEqual(got, []int{0}) || r.Queued() != 0 {
		t.Fatal("initial snapshot was lost", got)
	}
	must(t, source.event.Emit(3))
	must(t, r.Dispatch())
	if !reflect.DeepEqual(got, []int{0, 4, 4}) || r.Queued() != 0 {
		t.Fatal("state changes were not coalesced in receiver order", got)
	}
	must(t, source.state.Set(4))
	if len(got) != 3 {
		t.Fatal("unchanged state was re-published")
	}
	if !errors.Is(source.state.Set(10), ErrStateCycle) || r.busy || len(r.changes) != 0 {
		t.Fatal("feedback was not bounded")
	}
	must(t, source.state.Set(5))
	if !reflect.DeepEqual(got, []int{0, 4, 4, 10, 11, 5}) {
		t.Fatal("cycle damaged later delivery", got)
	}
}

func TestTypedPortsRejectInvalidBindingsBeforeActivation(t *testing.T) {
	for _, test := range []struct {
		want error
		kind string
	}{
		{ErrType, "mismatch"}, {ErrType, "lease"}, {ErrType, "nested lease"}, {ErrType, "interface"}, {ErrUnavailable, "missing"}, {ErrInvalid, "duplicate"},
	} {
		t.Run(test.kind, func(t *testing.T) {
			compiled, _ := compileFixture(t, map[string]string{
				"resources/scenes/main.json": `{"behavior":"Start","modules":[],"connections":[{"from":"Output","to":"Input"}]}`,
				"main.go":                    "",
			})
			registry := Registry{}
			must(t, registry.RegisterScene("main.json", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
				Ports: func(p *Ports, m *portProbe) {
					p.Out("Output", &m.event)
					switch test.kind {
					case "mismatch":
						p.In("Input", func(*Context, bool) error { return nil })
					case "lease":
						p.State("Lease", new(State[RenderOutputHandle]))
					case "nested lease":
						p.State("Lease", new(State[struct{ Values [2]RenderOutputHandle }]))
					case "interface":
						p.State("Dynamic", new(State[struct{ Err error }]))
					case "duplicate":
						p.In("Input", func(*Context, int) error { return nil })
						p.In("Input", func(*Context, int) error { return nil })
					}
				},
			}))
			r := newFixture(t, compiled, registry, Options{})
			if _, err := r.Manager().StartEntry(); !errors.Is(err, test.want) || r.world.EntityCount() != 0 || r.Manager().Active() != nil {
				t.Fatalf("invalid binding remained mounted, err=%v", err)
			}
		})
	}
}

func TestTypedPortsIsolateFailedPreparationAndResume(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/project.json":     `{"entry":"main.json","scenes":["main.json","next.json"]}`,
		"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"mod"}],"exitPolicy":"retain","connections":[{"from":"a.Event","to":"a.Handle"}]}`,
		"resources/scenes/next.json": `{"modules":[{"id":"a","mod":"mod"}],"connections":[{"from":"a.State","to":"a.Handle"}]}`,
		"mod/mod.json":               `{"behavior":"Mod"}`, "mod/mod.go": "",
	})
	var first, second *portProbe
	var total int
	fail := true
	registry := Registry{}
	must(t, registry.RegisterMod("mod", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			p.Out("Event", &m.event)
			p.State("State", &m.state)
			p.In("Handle", func(_ *Context, n int) error {
				if m == second && fail {
					return ErrInvalid
				}
				total += n
				return nil
			})
		},
		Install: func(c *Context, m *portProbe) error {
			if c.scene.ID() == "main.json" {
				first = m
				return nil
			}
			second = m
			if !errors.Is(first.event.Emit(100), ErrUnavailable) || !errors.Is(first.state.Set(200), ErrUnavailable) {
				t.Fatal("foreground publisher used preparation storage")
			}
			return m.state.Set(10)
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	active, err := r.Manager().StartEntry()
	must(t, err)
	must(t, first.event.Emit(5))
	if _, err = r.Manager().Preload(ScenePreloadRequest{Scene: "next.json"}); !errors.Is(err, ErrInvalid) ||
		r.Manager().Active() != active || r.Queued() != 1 || len(r.prepareWorkspace.changes) != 0 || total != 0 {
		t.Fatalf("failed preparation leaked or damaged foreground: %v", err)
	}
	must(t, r.Dispatch())
	fail = false
	ready, err := r.Manager().Preload(ScenePreloadRequest{Scene: "next.json"})
	must(t, err)
	if total != 15 || !errors.Is(second.state.Set(20), ErrUnavailable) {
		t.Fatalf("ready state delivered outside preparation: %d", total)
	}
	must(t, r.Manager().Activate(ready, SceneActivationOptions{}))
	must(t, r.Dispatch())
	if !errors.Is(first.event.Emit(7), ErrUnavailable) {
		t.Fatal("suspended source accepted an event")
	}
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "main.json"}))
	must(t, r.Dispatch())
	must(t, first.event.Emit(7))
	must(t, r.Dispatch())
	if total != 22 || r.Manager().Active() != active {
		t.Fatal("resumed publisher lost its connections")
	}
}

func warmPorts(tb testing.TB) func() {
	tb.Helper()
	r, _, source := testPorts(tb, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			p.In("Handle", func(_ *Context, n int) error { return m.state.Set(n) })
			p.In("Observe", func(*Context, int) error { return nil })
		},
	}, 1)
	n := 0
	return func() {
		n++
		if err := source.event.Emit(n); err != nil {
			panic(err)
		}
		if err := r.Dispatch(); err != nil {
			panic(err)
		}
	}
}

func TestTypedPortsDoNotAllocateWarm(t *testing.T) {
	step := warmPorts(t)
	for range 4 {
		step()
	}
	if n := testing.AllocsPerRun(1000, step); n != 0 {
		t.Fatalf("warm typed event and state delivery allocated %g times", n)
	}
}

func BenchmarkTypedPorts(b *testing.B) {
	step := warmPorts(b)
	for range 4 {
		step()
	}
	b.ReportAllocs()
	for b.Loop() {
		step()
	}
}

func TestTypedPortsIdleAndExplicitInput(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"behavior":"Main","modules":[{"id":"a","mod":"mod"}],"connections":[{"from":"$input","to":"a.Input"},{"from":"a.State","to":"Observe"}]}`,
		"main.go":                    "", "mod/mod.json": `{"behavior":"Mod"}`, "mod/mod.go": "",
	})
	var source *portProbe
	var snapshots []int
	var wakes, inputs, startup int
	registry := Registry{}
	must(t, registry.RegisterScene("main.json", func() Signal { return Signal{} }, Lifecycle[Signal]{
		Ports: func(p *Ports, _ *Signal) {
			p.In("Observe", func(_ *Context, n int) error { snapshots = append(snapshots, n); return nil })
		},
		OnMessage: func(_ *Context, _ *Signal, m Message) error {
			if m.Topic == InputTopic {
				t.Fatal("explicit input also delivered to OnMessage")
			}
			if m.Topic == "scene.startup" {
				startup++
			}
			return nil
		},
	}))
	must(t, registry.RegisterMod("mod", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			source = m
			p.Out("Unused", &m.event)
			p.State("State", &m.state)
			p.In("Input", func(_ *Context, _ Input) error {
				inputs++
				if err := m.state.Set(99); err != nil {
					return err
				}
				return m.state.Set(1)
			})
		},
		Install: func(_ *Context, m *portProbe) error {
			// The only queue entry is reserved for scene.startup.
			if err := m.event.Emit(10); err != nil {
				return err
			}
			return m.state.Set(1)
		},
		FrameUpdate: func(_ *Context, m *portProbe, _ Tick) error { return m.state.Set(2) },
	}))
	r := newFixture(t, compiled, registry, Options{EventCapacity: 1, Wake: func() { wakes++ }})
	_, err := r.Manager().StartEntry()
	must(t, err)
	if _, allocated := r.typedStores[reflect.TypeFor[int]()]; allocated {
		t.Fatal("unconnected event or state reserved payload banks")
	}
	wakes = 0
	must(t, source.event.Emit(9))
	must(t, r.HandleInput(scene.InputEvent{Kind: scene.InputEventKeyDown}))
	must(t, r.UpdateFrame(.02))
	if inputs != 1 || startup != 1 || !reflect.DeepEqual(snapshots, []int{1, 2}) || wakes != 0 || r.NeedsTick() {
		t.Fatalf("inputs=%d startup=%d values=%v wakes=%d queued=%d", inputs, startup, snapshots, wakes, r.Queued())
	}
	must(t, source.state.Set(3))
	must(t, source.state.Set(3))
	if wakes != 1 || !reflect.DeepEqual(snapshots, []int{1, 2, 3}) || r.NeedsTick() {
		t.Fatal("idle state did not wake exactly once", wakes, snapshots)
	}
}

func TestTypedStateFailedEnterDiscardsPendingSnapshot(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"behavior":"Main","modules":[],"connections":[{"from":"State","to":"Observe"}]}`,
		"main.go":                    "",
	})
	var snapshots []int
	fail := true
	registry := Registry{}
	must(t, registry.RegisterScene("main.json", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			p.State("State", &m.state)
			p.In("Observe", func(_ *Context, n int) error { snapshots = append(snapshots, n); return nil })
		},
		Install: func(_ *Context, m *portProbe) error { return m.state.Set(1) },
		Enter: func(_ *Context, m *portProbe, _ SceneStartup) error {
			if err := m.state.Set(2); err != nil {
				return err
			}
			if fail {
				return ErrInvalid
			}
			return nil
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	ready, err := r.Manager().Preload(ScenePreloadRequest{Scene: "main.json"})
	must(t, err)
	if _, err := r.Manager().StartEntry(); !errors.Is(err, ErrInvalid) || ready.State() != SceneReady || !reflect.DeepEqual(snapshots, []int{1}) {
		t.Fatalf("failed activation leaked snapshot: values=%v state=%v err=%v", snapshots, ready.State(), err)
	}
	fail = false
	active, err := r.Manager().StartEntry()
	must(t, err)
	if active != ready || !reflect.DeepEqual(snapshots, []int{1, 2}) {
		t.Fatal("retry lost the snapshot", snapshots)
	}
}

func TestTypedInputSourceKeepsOwnershipPrivate(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"button","mod":"view"},{"id":"input","mod":"logic"}],
			"connections":[{"from":"$input","to":"input.Receive"}]}`,
		"view/mod.json":  `{"elements":[{"id":"hit","components":{"size":[20,20],"input":{"pointer":true}}}]}`,
		"logic/mod.json": `{"space":"none","behavior":"Mod"}`, "logic/mod.go": "",
	})
	var sources []string
	var registry Registry
	must(t, registry.RegisterMod("logic", func() Signal { return Signal{} }, Lifecycle[Signal]{
		Ports: func(p *Ports, _ *Signal) {
			p.In("Receive", func(c *Context, input Input) error {
				sources = append(sources, input.Source())
				if input.Event.Entity != 0 || input.Event.Path != nil {
					t.Fatal("raw input leaked entity identifiers")
				}
				if _, ok := c.Get[scene.Size2D](input.Target); ok {
					t.Fatal("receiver acquired foreign entity access")
				}
				if input.Event.Kind == scene.InputEventTap && input.Element != "hit" {
					t.Fatal("lost private element name")
				}
				return nil
			})
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	s, err := r.Manager().StartEntry()
	must(t, err)
	hit, err := s.modules[0].Element("hit")
	must(t, err)
	must(t, r.HandleInput(scene.InputEvent{Kind: scene.InputEventTap, Entity: hit.entity}))
	must(t, r.HandleInput(scene.InputEvent{Kind: scene.InputEventKeyDown}))
	if !reflect.DeepEqual(sources, []string{"button", ""}) || r.NeedsTick() {
		t.Fatalf("unexpected input sources %q or pending work", sources)
	}
}

func TestTypedStateRetryAfterReceiverFailure(t *testing.T) {
	var attempts int
	_, _, m := testPorts(t, Lifecycle[portProbe]{
		Ports: func(p *Ports, _ *portProbe) {
			p.In("Handle", func(*Context, int) error { return nil })
			p.In("Observe", func(_ *Context, _ int) error {
				attempts++
				if attempts == 1 {
					return ErrInvalid
				}
				return nil
			})
		},
	}, 1)
	if !errors.Is(m.state.Set(1), ErrInvalid) {
		t.Fatal("lost receiver error")
	}
	must(t, m.state.Set(1))
	must(t, m.state.Set(1))
	if attempts != 2 {
		t.Fatalf("expected one retry, got %d attempts", attempts)
	}
}

func TestTypedPortsAllocateOnlyConnectedEndpoints(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"sender","mod":"logic"},{"id":"receiver","mod":"logic"},{"id":"idle","mod":"logic"}],
			"connections":[{"from":"sender.Action","to":"receiver.Handle"}]}`,
		"logic/mod.json": `{"space":"none","behavior":"Mod"}`, "logic/mod.go": "",
	})
	var probes []*bindingProbe
	var registry Registry
	must(t, registry.RegisterMod("logic", func() bindingProbe { return bindingProbe{} }, Lifecycle[bindingProbe]{
		Ports: func(p *Ports, m *bindingProbe) {
			probes = append(probes, m)
			p.Out("Action", &m.action)
			p.State("Frame", &m.frame)
			if p.HasInput("Handle") {
				p.In("Handle", m.handle)
			}
			// Hand-written bindings can omit the HasInput guard.
			p.In("Receive", m.receive)
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	s, err := r.Manager().StartEntry()
	must(t, err)
	for i, m := range probes {
		c := &s.modules[i]
		if (m.action.port != nil) != (i == 0) || m.frame.port != nil || (c.inputs != nil) != (i == 1) ||
			r.inputStore != nil || s.binding != nil {
			t.Fatalf("instance %s retained unused storage", c.name)
		}
	}
	var unbound bindingProbe
	if unbound.action.Emit(0) != ErrInvalid || unbound.frame.Set([128]uint64{}) != ErrInvalid {
		t.Fatal("unbound ports must remain invalid")
	}
	idle := *probes[2]
	must(t, idle.action.Emit(1))
	must(t, idle.frame.Set([128]uint64{2}))
	if r.NeedsTick() {
		t.Fatal("idle outputs woke the runtime")
	}
	must(t, s.modules[2].Dispose())
	if idle.action.Emit(0) != ErrDisposed || idle.frame.Set([128]uint64{}) != ErrDisposed {
		t.Fatal("unconnected outputs lost their owner's lifetime")
	}
}

func TestTypedPortsRejectDuplicateUnconnectedNames(t *testing.T) {
	for _, kind := range []string{"receiver", "output", "field"} {
		t.Run(kind, func(t *testing.T) {
			compiled, _ := compileFixture(t, map[string]string{"resources/scenes/main.json": `{"modules":[]}`})
			var registry Registry
			must(t, registry.RegisterScene("main.json", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
				Ports: func(p *Ports, m *portProbe) {
					switch kind {
					case "receiver":
						for range 2 {
							p.In("Handle", func(*Context, int) error { return nil })
						}
					case "output":
						p.Out("Value", &m.event)
						p.State("Value", &m.state)
					case "field":
						p.Out("Event", &m.event)
						p.Out("Other", &m.event)
					}
				},
			}))
			r := newFixture(t, compiled, registry, Options{})
			if _, err := r.Manager().StartEntry(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("duplicate %s accepted: %v", kind, err)
			}
		})
	}
}

func TestPortBindingSharesRepeatedEndpoints(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[{"id":"a","mod":"m"},{"id":"b","mod":"m"}],
			"connections":[{"from":"a.Signal","to":"a.Signal"},{"from":"b.Signal","to":"a.Signal"},{"from":"a.Signal","to":"b.Signal"}]}`,
		"m/mod.json": `{"behavior":"Mod"}`, "m/mod.go": "",
	})
	var registry Registry
	var got []int
	var sources []*portProbe
	must(t, registry.RegisterMod("m", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			sources = append(sources, m)
			p.Out("Signal", &m.event)
			p.In("Signal", func(c *Context, n int) error {
				got = append(got, 10*c.index+n)
				return nil
			})
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	_, err := r.Manager().StartEntry()
	must(t, err)
	if r.stateOps != nil {
		t.Fatal("event-only scene installed the state scheduler")
	}
	must(t, sources[0].event.Emit(1))
	must(t, sources[1].event.Emit(2))
	must(t, r.Dispatch())
	if !reflect.DeepEqual(got, []int{1, 11, 2}) {
		t.Fatalf("wrong delivery order or missing receiver: %v", got)
	}
}

func TestPortNamesAcrossInlineLimit(t *testing.T) {
	p := Ports{links: make([]portBinding, 6), slots: make(map[uint64]uint32)}
	for i, name := range []string{"alpha", "beta", "gamma"} {
		p.reserve(-1, portName{name, true}, 2*i)
		p.reserve(0, portName{name, false}, 2*i+1)
	}
	p.owner = &Context{index: -1}
	for i, name := range []string{"alpha", "beta", "gamma"} {
		if !p.HasInput(name) || p.bind(name, true, true) != &p.links[2*i] || p.bind(name, false, true) != nil {
			t.Fatalf("wrong scene port for %q", name)
		}
	}
	p.owner = &Context{index: 0}
	for i, name := range []string{"alpha", "beta", "gamma"} {
		if p.HasInput(name) || p.bind(name, false, true) != &p.links[2*i+1] || p.err != nil {
			t.Fatalf("wrong module port for %q", name)
		}
	}
	p.bind("unused", true, true)
	p.bind("unused", true, true)
	if p.err != ErrInvalid {
		t.Fatal("duplicate unused port accepted after spilling names to the map")
	}
}
