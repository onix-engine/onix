package module

import (
	"errors"
	"slices"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func transitionFixture(t testing.TB, hooks Lifecycle[portProbe], options Options) (*Runtime, *Scene, *portProbe) {
	t.Helper()
	compiled, _ := compileFixture(t, map[string]string{
		"resources/project.json": `{"entry":"main.json","scenes":["main.json","next.json"]}`,
		"resources/scenes/main.json": `{"modules":[{"id":"box","mod":"resources/box"}],"exitPolicy":"retain",
			"connections":[{"from":"box.Counter","to":"box.Display"},{"from":"box.Action","to":"box.Handle"}]}`,
		"resources/scenes/next.json": `{"modules":[],"exitPolicy":"retain"}`,
		"resources/box/mod.json":     `{"behavior":"Mod","slots":{"level":{"type":"int"}}}`,
		"resources/box/mod.go":       "",
	})
	var registry Registry
	var behavior *portProbe
	bind := hooks.Ports
	hooks.Ports = func(p *Ports, m *portProbe) {
		behavior = m
		p.State("Counter", &m.state)
		p.Out("Action", &m.event)
		bind(p, m)
	}
	must(t, registry.RegisterMod("resources/box", func() portProbe { return portProbe{} }, hooks))
	r := newFixture(t, compiled, registry, options)
	entry, err := r.Manager().StartEntry()
	must(t, err)
	return r, entry, behavior
}

func TestSceneTransitionCommitsLeaveBeforeSuspending(t *testing.T) {
	var target ecs.Entity
	var received int
	r, entry, _ := transitionFixture(t, Lifecycle[portProbe]{
		Ports: func(p *Ports, _ *portProbe) {
			p.In("Display", func(c *Context, n int) error {
				received = n
				return c.Content().Insert(target, boundaryExtra{Number: n})
			})
			p.In("Handle", func(*Context, int) error { return nil })
		},
		Exit: func(c *Context, m *portProbe) error {
			target = c.Content().Spawn(ecs.NewBundle(0))
			return m.state.Set(1)
		},
		Suspend: func(_ *Context, m *portProbe) error { return m.state.Set(2) },
	}, Options{})
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "next.json"}))
	must(t, r.Dispatch())
	extra, ok := r.world.Get[boundaryExtra](target)
	if received != 2 || !ok || extra.Number != 2 || entry.state != SceneSuspended || r.NeedsTick() ||
		r.privateCommands != 0 || len(r.pendingEntities) != 0 || len(r.commands) != 0 {
		t.Fatalf("suspend left state or commands pending: received=%d component=%v commands=%d needsTick=%v", received, ok, r.privateCommands, r.NeedsTick())
	}
}

func TestSceneTransitionInheritsVisibilityWithoutEditingChildren(t *testing.T) {
	for _, space := range []string{"ui", "world"} {
		t.Run(space, func(t *testing.T) {
			compiled, _ := compileFixture(t, map[string]string{
				"resources/project.json":        `{"entry":"main.json","scenes":["main.json","overlay.json","next.json"]}`,
				"resources/scenes/main.json":    `{"modules":[{"id":"box","mod":"box"}],"exitPolicy":"retain"}`,
				"resources/scenes/overlay.json": `{"modules":[]}`,
				"resources/scenes/next.json":    `{"modules":[]}`,
				"box/mod.json":                  `{"space":"` + space + `"}`,
			})
			r := newFixture(t, compiled, Registry{}, Options{})
			main, err := r.Manager().StartEntry()
			must(t, err)
			content := main.modules[0].Content()
			child := content.Spawn(ecs.NewBundle(0))
			bundle := ecs.NewBundle(1)
			bundle.Put(scene.Visibility{Visible: false})
			hidden := content.Spawn(bundle)
			check := func(active, visible bool) {
				t.Helper()
				if r.world.Has[scene.Visibility](child) || !r.world.Has[scene.Visibility](hidden) || scene.IsVisible(r.world, hidden) {
					t.Fatal("transition changed local visibility components")
				}
				if scene.IsActive(r.world, child) != active || scene.IsVisible(r.world, child) != visible ||
					scene.IsInteractive(r.world, child) != (active && visible) {
					t.Fatalf("wanted inherited activity=%v visibility=%v", active, visible)
				}
			}
			check(true, true)
			must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "overlay.json", Overlay: true}))
			must(t, r.Dispatch())
			check(false, true)
			must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "next.json"}))
			must(t, r.Dispatch())
			check(false, false)
			must(t, r.Manager().Activate(main, SceneActivationOptions{}))
			must(t, r.Dispatch())
			check(true, true)
		})
	}
}

func BenchmarkRetainedSceneSwitch(b *testing.B) {
	compiled, registry, _ := managerFixture(b)
	for i := range compiled.Scenes {
		compiled.Scenes[i].ExitPolicy = project.SceneExitRetain
	}
	r := newFixture(b, compiled, registry, Options{})
	first, err := r.Manager().StartEntry()
	must(b, err)
	content := first.modules[0].Content()
	prefab := content.PreparePrefab(ecs.NewBundle(0))
	for range 1024 {
		content.SpawnPrefab(prefab)
	}
	second, err := r.Manager().Preload(ScenePreloadRequest{Scene: "game.json"})
	must(b, err)
	activate := func(s *Scene) {
		must(b, r.Manager().Activate(s, SceneActivationOptions{}))
		must(b, r.Dispatch())
	}
	activate(second)
	activate(first)
	b.ReportAllocs()
	for b.Loop() {
		activate(second)
		activate(first)
	}
}

func TestSceneTransitionDoesNotReplayPreviousActivation(t *testing.T) {
	var events, observed int
	r, entry, m := transitionFixture(t, Lifecycle[portProbe]{
		Ports: func(p *Ports, _ *portProbe) {
			p.In("Display", func(*Context, int) error { return nil })
			p.In("Handle", func(_ *Context, n int) error { events += n; return nil })
		},
		Install: func(c *Context, _ *portProbe) error {
			return OnSlotsChange(c, []string{"level"}, func(*Context) error { observed++; return nil })
		},
	}, Options{})
	writer, err := entry.SlotWriter("box", "level")
	must(t, err)
	level, err := entry.modules[0].Slot("level")
	must(t, err)
	must(t, m.event.Emit(5))
	must(t, level.Set(project.SlotValue{Type: project.IntValue, Integer: 1}))
	must(t, writer.Write(project.SlotValue{Type: project.IntValue, Integer: 9}))
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "next.json"}))
	must(t, r.Update(0))
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "main.json"}))
	must(t, r.Update(0))
	must(t, r.Dispatch())
	current, err := level.Read[int64]()
	must(t, err)
	if events != 0 || observed != 0 || current != 1 || r.NeedsTick() {
		t.Fatalf("resumed scene replayed old traffic: events=%d observed=%d level=%d", events, observed, current)
	}
	must(t, m.event.Emit(3))
	must(t, level.Set(project.SlotValue{Type: project.IntValue, Integer: 2}))
	must(t, r.Dispatch())
	if events != 3 || observed != 1 {
		t.Fatal("resumed scene did not accept fresh events")
	}
}

func TestSceneTransitionRejectsNestedSwitch(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/project.json":     `{"entry":"main.json","scenes":["main.json","next.json"]}`,
		"resources/scenes/main.json": `{"modules":[],"exitPolicy":"retain"}`,
		"resources/scenes/next.json": `{"modules":[]}`,
	})
	var nested error
	var registry Registry
	must(t, registry.RegisterScene("main.json", func() Signal { return Signal{} }, Lifecycle[Signal]{
		Exit: func(c *Context, _ *Signal) error {
			nested = c.Switch(SceneSwitchRequest{Scene: "main.json"})
			return nil
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	_, err := r.Manager().StartEntry()
	must(t, err)
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "next.json"}))
	must(t, r.Dispatch())
	if !errors.Is(nested, ErrBusy) || r.Manager().Active().ID() != "next.json" {
		t.Fatalf("nested switch returned %v", nested)
	}
}

func TestSceneTransitionPreservesOnlySwitchResults(t *testing.T) {
	for _, policy := range []project.SceneExitPolicy{project.SceneExitDestroy, project.SceneExitRetain} {
		t.Run(string(policy), func(t *testing.T) {
			compiled, registry, p := managerFixture(t)
			compiled.Scenes[compiled.Entry].ExitPolicy = policy
			r := newFixture(t, compiled, registry, Options{EventCapacity: 2, RequestCapacity: 1})
			source, err := r.Manager().StartEntry()
			must(t, err)
			lease := newVisualOutput(t)
			must(t, source.context.Send(SceneTarget, "queued", lease.output))
			request, err := source.context.BindRequester[Signal, int]("pending")
			must(t, err)
			id, err := request.Send(Signal{}, RequestOptions{})
			must(t, err)
			must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "game.json"}))
			must(t, r.Update(0))
			if lease.destroyed != 1 || r.Pending() != 0 || r.Cancel(id) != ErrCanceled {
				t.Fatal("outgoing scene retained a payload or request")
			}
			if policy == project.SceneExitRetain {
				if r.Queued() != 2 {
					t.Fatal("missing foreground or suspended switch result")
				}
			} else {
				if r.Queued() != 1 {
					t.Fatal("destroyed scene retained pending messages")
				}
				must(t, r.Manager().Active().context.Send(SceneTarget, "ack", "fresh"))
			}
			must(t, r.Dispatch())
			if policy == project.SceneExitRetain && (p.results != 1 || p.result.To != "game.json") ||
				policy == project.SceneExitDestroy && p.ack != "fresh" || r.Queued() != 0 {
				t.Fatalf("queued traffic was not replaced correctly: %+v", p)
			}
		})
	}
}

func TestSceneTransitionRapidReturnKeepsResultOrder(t *testing.T) {
	compiled, registry, _ := managerFixture(t)
	for i := range compiled.Scenes {
		compiled.Scenes[i].ExitPolicy = project.SceneExitRetain
	}
	var got []project.SceneID
	for _, id := range []project.SceneID{"main.json", "game.json"} {
		registry.scenes[id] = func(c *Context) error {
			return handleValue(c, "scene.switch.result", func(_ *Context, result SceneSwitchResult) error {
				got = append(got, result.To)
				return nil
			})
		}
	}
	r := newFixture(t, compiled, registry, Options{EventCapacity: 1})
	_, err := r.Manager().StartEntry()
	must(t, err)
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "game.json"}))
	must(t, r.UpdateFrame(0))
	// The same payload type and topic do not grant a business event the
	// lifetime of an engine-issued result.
	must(t, r.Manager().Active().context.Send(SceneTarget, "scene.switch.result", SceneSwitchResult{To: "expired"}))
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "main.json"}))
	must(t, r.UpdateFrame(0))
	must(t, r.Dispatch())
	if !slices.Equal(got, []project.SceneID{"game.json", "game.json", "main.json", "main.json"}) {
		t.Fatalf("wrong switch result order: %v", got)
	}
}

func TestSceneTransitionReservesBothResultsBeforeCommit(t *testing.T) {
	compiled, registry, probe := managerFixture(t)
	compiled.Scenes[compiled.Entry].ExitPolicy = project.SceneExitRetain
	var got []string
	registry.scenes["game.json"] = func(c *Context) error {
		c.message = func(m Message) error {
			if m.Topic != "scene.startup" {
				got = append(got, m.Topic)
			}
			return nil
		}
		return nil
	}
	r := newFixture(t, compiled, registry, Options{EventCapacity: 1, CommandCapacity: 1})
	main, err := r.Manager().StartEntry()
	must(t, err)
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "game.json"}))
	must(t, r.Dispatch())
	game := r.Manager().Active()
	if game == main || main.State() != SceneSuspended || r.Queued() != 2 {
		t.Fatal("switch did not queue both results")
	}
	must(t, game.context.Send(SceneTarget, "fresh", Signal{}))
	if err := game.context.Send(SceneTarget, "overflow", Signal{}); err != ErrQueueFull {
		t.Fatal("ordinary event capacity was not enforced", err)
	}
	if err := r.Manager().Activate(main, SceneActivationOptions{}); err != ErrCommandFull {
		t.Fatal("another switch was accepted without room for its results", err)
	}
	must(t, r.Dispatch())
	if probe.results != 1 || probe.result.To != "game.json" || probe.result.Err != nil ||
		!slices.Equal(got, []string{"scene.switch.result", "fresh"}) || r.Queued() != 0 {
		t.Fatalf("missing or reordered notifications: source=%+v target=%v", probe, got)
	}
	must(t, r.Manager().Activate(main, SceneActivationOptions{}))
	must(t, r.Dispatch())
	if r.Manager().Active() != main {
		t.Fatal("dispatch did not release the result reservation")
	}
}

func TestSceneTransitionFailureSurvivesFullEventQueue(t *testing.T) {
	compiled, registry, probe := managerFixture(t)
	r := newFixture(t, compiled, registry, Options{EventCapacity: 1})
	main, err := r.Manager().StartEntry()
	must(t, err)
	writer, err := main.SlotWriter("button", "text")
	must(t, err)
	must(t, writer.Write(project.SlotValue{Type: project.StringValue, String: "kept"}))
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "broken.json"}))
	must(t, r.UpdateFrame(0))
	if r.Manager().Active() != main || r.Queued() != 2 {
		t.Fatal("failure displaced the foreground event or lost its result")
	}
	must(t, r.Dispatch())
	text, err := writer.slot.Read[string]()
	must(t, err)
	if text != "kept" || probe.results != 1 || !errors.Is(probe.result.Err, ErrInvalid) {
		t.Fatalf("slot=%q result=%+v", text, probe.result)
	}
}

func TestSwitchResultLeavesSpaceForSlotObservers(t *testing.T) {
	compiled, registry, probe := managerFixture(t)
	observed := 0
	registry.mods["button"] = func(c *Context) error {
		return OnSlotsChange(c, []string{"text"}, func(*Context) error {
			observed++
			return nil
		})
	}
	r := newFixture(t, compiled, registry, Options{EventCapacity: 1})
	main, err := r.Manager().StartEntry()
	must(t, err)
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "broken.json"}))
	must(t, r.Dispatch())
	slot, err := main.modules[0].Slot("text")
	must(t, err)
	must(t, slot.Set(project.SlotValue{Type: project.StringValue, String: "changed"}))
	if err := main.context.Send(SceneTarget, "extra", Signal{}); err != ErrQueueFull {
		t.Fatal("slot observation did not consume the application event slot", err)
	}
	must(t, r.Dispatch())
	if observed != 1 || probe.results != 1 || !errors.Is(probe.result.Err, ErrInvalid) || r.Queued() != 0 {
		t.Fatalf("observed=%d results=%d err=%v", observed, probe.results, probe.result.Err)
	}
}

func TestSceneTransitionFailedExitKeepsForegroundAndResumeKind(t *testing.T) {
	compiled, registry, probe := managerFixture(t)
	compiled.Scenes[compiled.Entry].ExitPolicy = project.SceneExitRetain
	var resumes, exits int
	install := registry.scenes["main.json"]
	registry.scenes["main.json"] = func(c *Context) error {
		if err := install(c); err != nil {
			return err
		}
		c.resume = func(SceneStartup) error { resumes++; return nil }
		return nil
	}
	installGame := registry.scenes["game.json"]
	registry.scenes["game.json"] = func(c *Context) error {
		if err := installGame(c); err != nil {
			return err
		}
		c.exit = func() error {
			exits++
			if exits == 1 {
				return ErrInvalid
			}
			return nil
		}
		return nil
	}
	r := newFixture(t, compiled, registry, Options{})
	main, err := r.Manager().StartEntry()
	must(t, err)
	must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "game.json", Overlay: true}))
	must(t, r.Dispatch())
	game := r.Manager().Active()
	must(t, game.context.Send(SceneTarget, "ack", "kept"))
	must(t, r.Manager().Activate(main, SceneActivationOptions{}))
	must(t, r.Update(0))
	if r.Manager().Active() != game || !game.foreground || main.State() != SceneSuspended || !main.rendered {
		t.Fatalf("failed leave changed committed states: source=%v destination=%v rendered=%v", game.State(), main.State(), main.rendered)
	}
	must(t, r.Dispatch())
	if probe.ack != "kept" {
		t.Fatal("foreground lost a message on rollback")
	}
	must(t, r.Manager().Activate(main, SceneActivationOptions{}))
	must(t, r.Dispatch())
	if resumes != 2 || exits != 2 || r.Manager().Active() != main {
		t.Fatalf("retry skipped hooks: resumes=%d exits=%d", resumes, exits)
	}
}

func TestSceneTransitionDiscardAndResumeDoNotAllocateWarm(t *testing.T) {
	compiled, registry, _ := managerFixture(t)
	for i := range compiled.Scenes {
		compiled.Scenes[i].ExitPolicy = project.SceneExitRetain
	}
	r := newFixture(t, compiled, registry, Options{EventCapacity: 1, RequestCapacity: 1})
	first, err := r.Manager().StartEntry()
	must(t, err)
	second, err := r.Manager().Preload(ScenePreloadRequest{Scene: "game.json"})
	must(t, err)
	request, err := first.context.BindRequester[int, int]("ask")
	must(t, err)
	old, err := second.Emitter[string]("ack")
	must(t, err)
	step := func() {
		if _, err := request.Send(1, RequestOptions{}); err != nil {
			panic(err)
		}
		if err := r.Manager().Activate(second, SceneActivationOptions{}); err != nil {
			panic(err)
		}
		if err := r.UpdateFrame(0); err != nil {
			panic(err)
		}
		if err := old.Emit("expired"); err != nil {
			panic(err)
		}
		if err := r.Manager().Activate(first, SceneActivationOptions{}); err != nil {
			panic(err)
		}
		if err := r.UpdateFrame(0); err != nil {
			panic(err)
		}
		if err := r.Dispatch(); err != nil {
			panic(err)
		}
	}
	for range 4 {
		step()
	}
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Fatalf("retained scene with queued traffic allocated %g times", n)
	}
	if r.Pending() != 0 || r.Queued() != 0 {
		t.Fatal("discarded traffic survived resumption")
	}
}

func TestSceneTransitionExplicitDisposalKeepsExitContextAlive(t *testing.T) {
	for _, mode := range []string{"dispose", "close"} {
		t.Run(mode, func(t *testing.T) {
			var exits, snapshots, destroys int
			r, s, _ := transitionFixture(t, Lifecycle[portProbe]{
				Ports: func(p *Ports, _ *portProbe) {
					p.In("Display", func(_ *Context, n int) error { snapshots += n; return nil })
					p.In("Handle", func(*Context, int) error { return nil })
				},
				Exit: func(c *Context, m *portProbe) error {
					exits++
					if !c.Alive() {
						return ErrDisposed
					}
					if err := c.runtime.Manager().Switch(SceneSwitchRequest{Scene: "next.json"}); err != ErrBusy {
						return errors.New("accepted a switch while disposing the foreground")
					}
					c.Content().Spawn(ecs.NewBundle(0))
					return m.state.Set(1)
				},
				Destroy: func(*Context, *portProbe) error { destroys++; return nil },
			}, Options{})
			if mode == "close" {
				must(t, r.Manager().Switch(SceneSwitchRequest{Scene: "next.json"}))
				must(t, r.Close())
			} else {
				must(t, s.Dispose())
			}
			if exits != 1 || snapshots != 1 || destroys != 1 || r.world.EntityCount() != 0 || r.NeedsTick() || r.privateCommands != 0 || r.busy {
				t.Fatalf("exit=%d snapshots=%d destroy=%d entities=%d work=%v", exits, snapshots, destroys, r.world.EntityCount(), r.NeedsTick())
			}
		})
	}
}

func TestSceneTransitionPreloadCannotMutateForegroundSlots(t *testing.T) {
	f := visualTestFixture(t, true)
	r := f.r
	r.compiled.Scenes = append(r.compiled.Scenes, project.CompiledScene{ID: "preload.json"})
	r.registry.scenes["preload.json"] = func(*Context) error {
		if err := f.text.Set(project.SlotValue{Type: project.StringValue, String: "foreign"}); err != ErrUnavailable {
			return errors.New("foreground slot accepted a write during preload")
		}
		if err := f.label.SetVisual(f.output); err != ErrUnavailable {
			return errors.New("foreground slot retained a lease during preload")
		}
		if f.s.Dispose() != ErrBusy || f.client.Dispose() != ErrBusy || r.Close() != ErrBusy {
			return errors.New("foreground lifetime changed during preload")
		}
		return nil
	}
	revision := f.text.Revision()
	_, err := r.Manager().Preload(ScenePreloadRequest{Scene: "preload.json"})
	must(t, err)
	if revision.stale() || f.pool.Leases() != 1 || r.Manager().Active() != f.s || !f.client.Alive() {
		t.Fatal("preparation leaked into the foreground")
	}
}

func TestScenePreparationRejectsReentrantRuntimeSteps(t *testing.T) {
	compiled, registry, p := managerFixture(t)
	registry.scenes["game.json"] = func(c *Context) error {
		r := c.runtime
		for _, err := range []error{
			r.Update(0), r.UpdateFrame(0), r.Dispatch(), r.PublishCollisions(),
			r.HandleInput(scene.InputEvent{Kind: scene.InputEventKeyDown}),
			r.HandleHTMLEvent(htmlui.Event{Entity: p.buttons[0].root, Kind: htmlui.EventClick}),
		} {
			if err != ErrBusy {
				t.Errorf("reentrant runtime step returned %v during Install", err)
			}
		}
		return nil
	}
	r := newFixture(t, compiled, registry, Options{})
	main, err := r.Manager().StartEntry()
	must(t, err)
	_, err = r.Manager().Preload(ScenePreloadRequest{Scene: "game.json"})
	must(t, err)
	if p.mainUpdates != 0 || r.tick != 0 || r.Queued() != 0 || r.Manager().Active() != main {
		t.Fatal("preparation advanced the foreground")
	}
	must(t, r.Update(0))
	if p.mainUpdates != 1 {
		t.Fatal("foreground did not resume normal scheduling")
	}
}
