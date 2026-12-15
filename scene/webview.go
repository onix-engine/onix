package scene

import (
	"errors"
	"math"
	"strconv"
	"sync"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/errutil"
)

// WebViewHandler handles a named invocation from a web page. Payload is the
// JSON text supplied by the page and the returned string is resolved back to
// the JavaScript Promise. Returning an error rejects that Promise.
type WebViewHandler func(payload string) (result string, err error)

// WebView is a native browser surface owned by an ECS entity. URL and HTML are
// mutually exclusive; URL takes precedence when both are set. Bounds are
// expressed in logical window pixels.
//
// The component is deliberately independent of any platform UI type. Install
// a WebViewRuntime resource and WebViewSystem to materialize it.
type WebView struct {
	OnInvoke WebViewInvoke
	Bindings map[string]WebViewHandler
	WebViewOptions
}

// NewWebView creates a visible WebView that navigates to url.
func NewWebView(url string) WebView {
	return WebView{WebViewOptions: WebViewOptions{URL: url, Visible: true}}
}

// NewWebViewHTML creates a visible WebView containing inline HTML.
func NewWebViewHTML(html string) WebView {
	return WebView{WebViewOptions: WebViewOptions{HTML: html, Visible: true}}
}

// Bind adds or replaces a named JavaScript invocation handler. Bindings are
// resolved from the current component on invocation, so changing the map does
// not recreate the native view.
func (w *WebView) Bind(name string, handler WebViewHandler) bool {
	if w == nil || name == "" || handler == nil {
		return false
	}
	if w.Bindings == nil {
		w.Bindings = make(map[string]WebViewHandler, 1)
	}
	w.Bindings[name] = handler
	return true
}

// Unbind removes a named JavaScript invocation handler.
func (w *WebView) Unbind(name string) bool {
	if w == nil || len(w.Bindings) == 0 {
		return false
	}
	if _, ok := w.Bindings[name]; !ok {
		return false
	}
	delete(w.Bindings, name)
	return true
}

// WebViewBounds is the logical rectangle occupied by a browser surface.
type WebViewBounds struct {
	X      float32
	Y      float32
	Width  float32
	Height float32
}

// WebViewOptions is passed to a platform backend when an instance is created.
type WebViewOptions struct {
	URL         string
	HTML        string
	Bounds      WebViewBounds
	Visible     bool
	DevTools    bool
	Transparent bool
}

// WebViewEventKind identifies a platform event delivered to ECS.
type WebViewEventKind uint8

const (
	WebViewEventReady WebViewEventKind = iota + 1
	WebViewEventMessage
	WebViewEventNavigation
	WebViewEventError
	WebViewEventClosed
)

// WebViewEvent is emitted through the ECS message queue by WebViewRuntime.
// Payload contains the raw JSON payload for WebViewEventMessage. Error is a
// stable text copy so events remain safe after a backend callback returns.
type WebViewEvent struct {
	Name    string
	Payload string
	URL     string
	Error   string
	Entity  ecs.Entity
	Kind    WebViewEventKind
}

// WebViewHandle is the platform-owned browser surface.
type WebViewHandle interface {
	Navigate(url string) error
	SetHTML(html string) error
	Eval(script string) error
	SetBounds(bounds WebViewBounds) error
	SetVisible(visible bool) error
	Destroy() error
}

// WebViewInvoke dispatches a named JavaScript bridge call to Go. The backend
// must call it on the platform UI thread and use the returned result to settle
// the JavaScript Promise.
type WebViewInvoke func(name, payload string) (result string, err error)

// WebViewBackend creates browser surfaces. The callback may be called by the
// backend at any time while the returned handle is alive.
type WebViewBackend interface {
	Create(options WebViewOptions, invoke WebViewInvoke, events func(WebViewEvent)) (WebViewHandle, error)
}

// ErrWebViewUnavailable indicates that the current target has no browser
// backend. WeChat builds intentionally return this error.
var ErrWebViewUnavailable = errors.New("ecs: webview is unavailable on this platform")

// WebViewRuntime owns native handles for all WebView components in one world.
// It is safe to reuse a runtime across frames; synchronization only invokes
// backend methods when component state has changed.
type WebViewRuntime struct {
	Backend WebViewBackend
	entries map[ecs.Entity]webViewEntry
	invokes map[ecs.Entity]webViewInvocation
	pending []WebViewEvent
	mu      sync.Mutex
	closed  bool
}

type webViewEntry struct {
	handle  WebViewHandle
	options WebViewOptions
}

type webViewInvocation struct {
	bindings map[string]WebViewHandler
	onInvoke WebViewInvoke
}

// NewWebViewRuntime creates a runtime using backend. A nil backend is valid
// and causes WebViewSystem to emit one unavailable event per entity.
func NewWebViewRuntime(backend WebViewBackend) *WebViewRuntime {
	return &WebViewRuntime{Backend: backend}
}

// Close destroys every materialized browser surface. It is idempotent.
func (r *WebViewRuntime) Close() error {
	if r == nil || r.closed {
		return nil
	}
	r.closed = true
	var first error
	for entity, entry := range r.entries {
		if entry.handle != nil {
			if err := entry.handle.Destroy(); err != nil && first == nil {
				first = errutil.Wrap("destroy webview "+strconv.FormatUint(uint64(entity), 10)+": ", err)
			}
		}
		delete(r.entries, entity)
	}
	r.mu.Lock()
	clear(r.invokes)
	r.mu.Unlock()
	if closer, ok := r.Backend.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil && first == nil {
			first = err
		}
	}
	r.mu.Lock()
	clear(r.pending)
	r.pending = nil
	r.mu.Unlock()
	return first
}

// Handle returns the native handle for entity after synchronization. The
// handle is owned by the runtime and must not be destroyed by the caller.
func (r *WebViewRuntime) Handle(entity ecs.Entity) (WebViewHandle, bool) {
	if r == nil || r.closed {
		return nil, false
	}
	entry, ok := r.entries[entity]
	return entry.handle, ok && entry.handle != nil
}

// Eval evaluates script in an existing browser surface.
func (r *WebViewRuntime) Eval(entity ecs.Entity, script string) error {
	handle, ok := r.Handle(entity)
	if !ok {
		return errors.New("ecs: webview " + strconv.FormatUint(uint64(entity), 10) + " is not materialized")
	}
	return handle.Eval(script)
}

// Navigate updates the component and immediately navigates an existing view.
func (r *WebViewRuntime) Navigate(world *ecs.World, entity ecs.Entity, url string) error {
	if world == nil {
		return errors.New("ecs: webview world is nil")
	}
	value := world.GetMut[WebView](entity)
	if value == nil {
		return errors.New("ecs: entity " + strconv.FormatUint(uint64(entity), 10) + " has no WebView component")
	}
	value.URL, value.HTML = url, ""
	if handle, exists := r.Handle(entity); exists {
		if err := handle.Navigate(url); err != nil {
			return err
		}
		entry := r.entries[entity]
		entry.options.URL, entry.options.HTML = url, ""
		r.entries[entity] = entry
	}
	return nil
}

func (r *WebViewRuntime) enqueue(entity ecs.Entity, event WebViewEvent) {
	if r == nil {
		return
	}
	event.Entity = entity
	r.mu.Lock()
	r.pending = append(r.pending, event)
	r.mu.Unlock()
}

func (r *WebViewRuntime) drain(world *ecs.World) {
	r.mu.Lock()
	pending := r.pending
	r.pending = nil
	r.mu.Unlock()
	for _, event := range pending {
		if event.Kind == WebViewEventClosed {
			delete(r.entries, event.Entity)
			r.mu.Lock()
			delete(r.invokes, event.Entity)
			r.mu.Unlock()
		}
		if world.IsAlive(event.Entity) && world.Has[WebView](event.Entity) {
			world.WriteMessage(event)
		}
	}
	clear(pending)
}

// WebViewSystem synchronizes WebView components into the runtime resource.
// It is intended for an update stage after scene/component mutations.
func WebViewSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "sync_webviews"
	}
	return ecs.SystemConfig{Name: name, System: syncWebViews}
}

// WebViewTaskCount keeps native browser callbacks serviced while a view exists.
// Installing the feature without any browser surfaces does not prevent idle.
func WebViewTaskCount(world *ecs.World) int {
	count := 0
	for range world.QueryEntities(ecs.Type[WebView]()).All {
		count++
	}
	return count
}

// EvalWebView evaluates script in a materialized WebView.
func EvalWebView(world *ecs.World, entity ecs.Entity, script string) error {
	if world == nil {
		return errors.New("ecs: webview world is nil")
	}
	runtime, ok := world.GetResource[*WebViewRuntime]()
	if !ok || runtime == nil {
		return ErrWebViewUnavailable
	}
	return runtime.Eval(entity, script)
}

// NavigateWebView updates a WebView URL and applies it immediately when its
// native handle already exists. A later synchronization pass retries the
// operation when the component was not materialized yet.
func NavigateWebView(world *ecs.World, entity ecs.Entity, url string) error {
	if world == nil {
		return errors.New("ecs: webview world is nil")
	}
	runtime, ok := world.GetResource[*WebViewRuntime]()
	if !ok || runtime == nil {
		return ErrWebViewUnavailable
	}
	return runtime.Navigate(world, entity, url)
}

func syncWebViews(context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	runtime, ok := context.World.GetResource[*WebViewRuntime]()
	if !ok || runtime == nil {
		return nil
	}
	if runtime.closed {
		return nil
	}
	if runtime.entries == nil {
		runtime.entries = make(map[ecs.Entity]webViewEntry)
	}
	if runtime.invokes == nil {
		runtime.invokes = make(map[ecs.Entity]webViewInvocation)
	}
	runtime.drain(context.World)
	for entity, access := range context.World.Query[WebView](ecs.Unscoped()).All {
		value := access.Get()
		value.Visible = value.Visible && IsInteractive(context.World, entity)

		runtime.syncEntity(context.World, entity, value)
	}
	for entity, entry := range runtime.entries {
		if context.World.IsAlive(entity) && context.World.Has[WebView](entity) {
			continue
		}
		if entry.handle != nil {
			_ = entry.handle.Destroy()
		}
		delete(runtime.entries, entity)
		runtime.mu.Lock()
		delete(runtime.invokes, entity)
		runtime.mu.Unlock()
	}
	return nil
}

func (r *WebViewRuntime) syncEntity(world *ecs.World, entity ecs.Entity, value WebView) {
	r.mu.Lock()
	r.invokes[entity] = webViewInvocation{bindings: value.Bindings, onInvoke: value.OnInvoke}
	r.mu.Unlock()
	next := value.WebViewOptions.normalized()
	entry, exists := r.entries[entity]
	if exists && entry.options == next {
		return
	}
	report := func(err error) {
		world.WriteMessage(WebViewEvent{Entity: entity, Kind: WebViewEventError, Error: err.Error()})
	}
	applied := &entry.options
	if entry.handle == nil || applied.DevTools != next.DevTools || applied.Transparent != next.Transparent {
		if entry.handle != nil {
			if err := entry.handle.Destroy(); err != nil {
				report(err)
				return
			}
		}
		handle, err := r.create(entity, next)
		if err != nil {
			report(err)
			handle = nil
		}
		// Remember failed creations until an option changes.
		r.entries[entity] = webViewEntry{handle: handle, options: next}
		return
	}
	if applied.URL != next.URL || applied.HTML != next.HTML {
		var err error
		if next.URL != "" {
			err = entry.handle.Navigate(next.URL)
		} else {
			err = entry.handle.SetHTML(next.HTML)
		}
		if err != nil {
			report(err)
		} else {
			applied.URL, applied.HTML = next.URL, next.HTML
		}
	}
	if applied.Bounds != next.Bounds {
		if err := entry.handle.SetBounds(next.Bounds); err != nil {
			report(err)
		} else {
			applied.Bounds = next.Bounds
		}
	}
	if applied.Visible != next.Visible {
		if err := entry.handle.SetVisible(next.Visible); err != nil {
			report(err)
		} else {
			applied.Visible = next.Visible
		}
	}
	r.entries[entity] = entry
}

func (r *WebViewRuntime) create(entity ecs.Entity, options WebViewOptions) (WebViewHandle, error) {
	if r.Backend == nil {
		return nil, ErrWebViewUnavailable
	}
	invoke := func(name, payload string) (string, error) {
		r.enqueue(entity, WebViewEvent{Kind: WebViewEventMessage, Name: name, Payload: payload})
		return r.invoke(entity, name, payload)
	}
	handle, err := r.Backend.Create(options, invoke, func(event WebViewEvent) { r.enqueue(entity, event) })
	if err == nil && handle == nil {
		return nil, errors.New("ecs: webview backend returned a nil handle")
	}
	return handle, err
}

func (o WebViewOptions) normalized() WebViewOptions {
	if o.URL != "" {
		o.HTML = ""
	}
	b := &o.Bounds
	b.X, b.Y = webViewCoordinate(b.X), webViewCoordinate(b.Y)
	b.Width, b.Height = max(0, webViewCoordinate(b.Width)), max(0, webViewCoordinate(b.Height))
	return o
}

func webViewCoordinate(value float32) float32 {
	if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
		return 0
	}
	return value
}

func (r *WebViewRuntime) invoke(entity ecs.Entity, name, payload string) (string, error) {
	if r == nil {
		return "", ErrWebViewUnavailable
	}
	r.mu.Lock()
	value, ok := r.invokes[entity]
	r.mu.Unlock()
	if !ok {
		return "", errors.New("ecs: webview entity " + strconv.FormatUint(uint64(entity), 10) + " no longer exists")
	}
	if handler := value.bindings[name]; handler != nil {
		return handler(payload)
	}
	if value.onInvoke != nil {
		return value.onInvoke(name, payload)
	}
	return "", errors.New("ecs: webview binding " + strconv.Quote(name) + " is not registered")
}
