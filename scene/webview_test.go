package scene

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
)

type webViewTestHandle struct {
	onDestroy   func()
	destroyErr  error
	navigateErr error
	navigate    []string
	html        []string
	bounds      []WebViewBounds
	visible     []bool
	destroy     int
}

func (h *webViewTestHandle) Navigate(url string) error {
	h.navigate = append(h.navigate, url)
	return h.navigateErr
}

func (h *webViewTestHandle) SetHTML(html string) error {
	h.html = append(h.html, html)
	return nil
}

func (*webViewTestHandle) Eval(string) error { return nil }

func (h *webViewTestHandle) SetBounds(bounds WebViewBounds) error {
	h.bounds = append(h.bounds, bounds)
	return nil
}

func (h *webViewTestHandle) SetVisible(visible bool) error {
	h.visible = append(h.visible, visible)
	return nil
}

func (h *webViewTestHandle) Destroy() error {
	h.destroy++
	if h.onDestroy != nil {
		h.onDestroy()
	}
	return h.destroyErr
}

type webViewTestBackend struct {
	handle  *webViewTestHandle
	options []WebViewOptions
	invoke  []WebViewInvoke
	events  []func(WebViewEvent)
}

func (b *webViewTestBackend) Create(options WebViewOptions, invoke WebViewInvoke, events func(WebViewEvent)) (WebViewHandle, error) {
	b.options = append(b.options, options)
	b.invoke = append(b.invoke, invoke)
	b.events = append(b.events, events)
	if b.handle == nil {
		b.handle = &webViewTestHandle{}
	}
	return b.handle, nil
}

func TestWebViewRuntimeSynchronizesChangesAndDestroys(t *testing.T) {
	world := ecs.NewWorld()
	backend := &webViewTestBackend{}
	runtime := NewWebViewRuntime(backend)
	world.InsertResource(runtime)
	entity := world.Spawn(ecs.NewBundle(0))
	reader := &ecs.MessageReader[WebViewEvent]{}
	if err := world.Insert(entity, NewWebView("https://example.test")); err != nil {
		t.Fatal(err)
	}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if len(backend.options) != 1 || len(backend.invoke) != 1 {
		t.Fatalf("create calls = %d, invoke callbacks = %d", len(backend.options), len(backend.invoke))
	}
	backend.events[0](WebViewEvent{Kind: WebViewEventReady})
	if events := reader.ReadInto(world, nil); len(events) != 0 {
		t.Fatalf("events were delivered before the next sync: %#v", events)
	}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	events := reader.ReadInto(world, nil)
	if len(events) != 1 || events[0].Entity != entity || events[0].Kind != WebViewEventReady {
		t.Fatalf("events after sync = %#v", events)
	}
	if got := backend.options[0].URL; got != "https://example.test" {
		t.Fatalf("url = %q", got)
	}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if len(backend.handle.navigate) != 0 {
		t.Fatalf("unexpected initial navigation calls: %v", backend.handle.navigate)
	}
	value := world.GetMut[WebView](entity)
	value.URL = ""
	value.HTML = "<strong>ready</strong>"
	value.Bounds = WebViewBounds{X: 2, Y: 3, Width: 40, Height: 20}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if len(backend.handle.html) != 1 || backend.handle.html[0] != value.HTML {
		t.Fatalf("html updates = %v", backend.handle.html)
	}
	if got := backend.handle.bounds; len(got) != 1 || got[0] != (WebViewBounds{X: 2, Y: 3, Width: 40, Height: 20}) {
		t.Fatalf("bounds updates = %v", got)
	}
	if err := NavigateWebView(world, entity, "https://next.example"); err != nil {
		t.Fatal(err)
	}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if len(backend.handle.navigate) != 1 || backend.handle.navigate[0] != "https://next.example" {
		t.Fatalf("navigate calls = %v", backend.handle.navigate)
	}
	value.DevTools = true
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if len(backend.options) != 2 || backend.options[1].DevTools != true || backend.handle.destroy != 1 {
		t.Fatalf("recreate options=%d devtools=%v destroys=%d", len(backend.options), backend.options[1].DevTools, backend.handle.destroy)
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	if backend.handle.destroy != 2 {
		t.Fatalf("destroy calls = %d", backend.handle.destroy)
	}
}

func TestWebViewBindingUsesCurrentComponent(t *testing.T) {
	world := ecs.NewWorld()
	backend := &webViewTestBackend{}
	world.InsertResource(NewWebViewRuntime(backend))
	entity := world.Spawn(ecs.NewBundle(0))
	reader := &ecs.MessageReader[WebViewEvent]{}
	value := NewWebViewHTML("<button></button>")
	if !value.Bind("add", func(payload string) (string, error) { return payload + "!", nil }) {
		t.Fatal("bind failed")
	}
	if err := world.Insert(entity, value); err != nil {
		t.Fatal(err)
	}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	result, err := backend.invoke[0]("add", "ok")
	if err != nil || result != "ok!" {
		t.Fatalf("invoke = %q, %v", result, err)
	}
	if err := WebViewSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	events := reader.ReadInto(world, nil)
	if len(events) != 1 || events[0].Kind != WebViewEventMessage || events[0].Name != "add" || events[0].Payload != "ok" {
		t.Fatalf("bridge events = %#v", events)
	}
	if _, err := backend.invoke[0]("missing", ""); err == nil || err.Error() != `ecs: webview binding "missing" is not registered` {
		t.Fatalf("missing binding error = %v", err)
	}
}

func TestWebViewRuntimeUnavailableEmitsError(t *testing.T) {
	world := ecs.NewWorld()
	world.InsertResource(NewWebViewRuntime(nil))
	entity := world.Spawn(ecs.NewBundle(0))
	if err := world.Insert(entity, NewWebView("https://example.test")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := WebViewSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
	}
	events := (&ecs.MessageReader[WebViewEvent]{}).ReadInto(world, nil)
	if len(events) != 1 || events[0].Entity != entity || events[0].Kind != WebViewEventError || events[0].Error != ErrWebViewUnavailable.Error() {
		t.Fatalf("events = %#v", events)
	}
}

func TestWebViewSwitchURLToHTMLAndBack(t *testing.T) {
	w := ecs.NewWorld()
	backend := &webViewTestBackend{}
	w.InsertResource(NewWebViewRuntime(backend))
	entity := w.Spawn(ecs.NewBundle(0))
	const url = "https://example.test"
	if err := w.Insert(entity, NewWebView(url)); err != nil {
		t.Fatal(err)
	}
	sync := func() {
		if err := WebViewSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	*w.GetMut[WebView](entity) = NewWebViewHTML("<b>ok</b>")
	sync()
	sync()
	*w.GetMut[WebView](entity) = NewWebView(url)
	sync()
	if len(backend.handle.html) != 1 || len(backend.handle.navigate) != 1 {
		t.Errorf("SetHTML calls = %d, Navigate calls = %d, expected one each", len(backend.handle.html), len(backend.handle.navigate))
	}
}

func TestWebViewRetriesOnlyFailedUpdates(t *testing.T) {
	w := ecs.NewWorld()
	backend := &webViewTestBackend{}
	w.InsertResource(NewWebViewRuntime(backend))
	spawner := w.NewSpawner1[WebView]()
	entity := spawner.Spawn(NewWebViewHTML("initial"))
	sync := func() {
		if err := WebViewSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	backend.handle.navigateErr = ErrWebViewUnavailable
	view := w.GetMut[WebView](entity)
	view.URL = "https://example.test"
	view.Bounds = WebViewBounds{Width: 10, Height: 20}
	sync()
	backend.handle.navigateErr = nil
	sync()
	sync()
	if len(backend.handle.navigate) != 2 || len(backend.handle.bounds) != 1 {
		t.Fatal("incorrect retry", backend.handle)
	}
}

func TestWebViewRecreationIgnoresRetiredCallbacks(t *testing.T) {
	w := ecs.NewWorld()
	backend := &webViewTestBackend{}
	runtime := NewWebViewRuntime(backend)
	w.InsertResource(runtime)
	view := NewWebView("https://example.test")
	calls := 0
	view.Bind("test", func(payload string) (string, error) {
		calls++
		return payload, nil
	})
	spawner := w.NewSpawner1[WebView]()
	entity := spawner.Spawn(view)
	run := func() {
		t.Helper()
		if err := WebViewSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
	}
	run()
	retired := backend.handle
	retired.onDestroy = func() {
		if _, err := backend.invoke[0]("test", "destroying"); err != ErrWebViewUnavailable {
			t.Error("callback was still active during destruction", err)
		}
		backend.events[0](WebViewEvent{Kind: WebViewEventClosed})
	}
	backend.handle = nil
	w.GetMut[WebView](entity).DevTools = true
	run()
	current := backend.handle
	backend.events[0](WebViewEvent{Kind: WebViewEventNavigation, URL: "old"})
	if _, err := backend.invoke[0]("test", "old"); err == nil || calls != 0 {
		t.Error("retired callback invoked a current binding")
	}
	backend.events[1](WebViewEvent{Kind: WebViewEventReady})
	run()
	if h, ok := runtime.Handle(entity); !ok || h != current || len(backend.options) != 2 || retired.destroy != 1 {
		t.Fatalf("stale close replaced the new handle, creates=%d", len(backend.options))
	}
	reader := &ecs.MessageReader[WebViewEvent]{}
	events := reader.ReadInto(w, nil)
	if len(events) != 1 || events[0].Kind != WebViewEventReady {
		t.Fatalf("unexpected events after recreation: %+v", events)
	}
	if got, err := backend.invoke[1]("test", "new"); err != nil || got != "new" || calls != 1 {
		t.Fatal("replacement lost its bindings", got, err)
	}
	backend.events[1](WebViewEvent{Kind: WebViewEventClosed})
	backend.events[1](WebViewEvent{Kind: WebViewEventNavigation, URL: "after close"})
	run()
	if len(backend.options) != 3 {
		t.Fatal("current handle close was ignored")
	}
	events = reader.ReadInto(w, nil)
	if len(events) != 2 || events[0].Kind != WebViewEventMessage || events[1].Kind != WebViewEventClosed {
		t.Fatalf("unexpected events around close: %+v", events)
	}
}

func TestWebViewFailedDestroyKeepsLiveBindings(t *testing.T) {
	w := ecs.NewWorld()
	backend := &webViewTestBackend{}
	w.InsertResource(NewWebViewRuntime(backend))
	view := NewWebViewHTML("initial")
	view.OnInvoke = func(name, payload string) (string, error) { return payload, nil }
	spawner := w.NewSpawner1[WebView]()
	entity := spawner.Spawn(view)
	system := WebViewSystem("")
	if err := system.Run(w); err != nil {
		t.Fatal(err)
	}
	backend.handle.destroyErr = ErrWebViewUnavailable
	w.GetMut[WebView](entity).Transparent = true
	if err := system.Run(w); err != nil {
		t.Fatal(err)
	}
	if got, err := backend.invoke[0]("echo", "live"); err != nil || got != "live" || len(backend.options) != 1 {
		t.Fatalf("failed destruction lost the live view: %q %v", got, err)
	}
	backend.handle.destroyErr = nil
	if err := system.Run(w); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.invoke[0]("echo", "old"); err != ErrWebViewUnavailable || len(backend.options) != 2 {
		t.Fatalf("successful retry did not retire old view: %v", err)
	}
}
