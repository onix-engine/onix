package html

import (
	"errors"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/html/markup"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/scene"
	uinode "github.com/onix-engine/onix/scene/node"
)

// Template is the immutable source of a component view. Its compiled DOM is
// reused by every component instance; mounting clones it before applying changes.
type Template struct {
	compiled *htmlComponentTemplate
	Source   string
}

// NewTemplate creates a component template from an HTML fragment.
func NewTemplate(source string) Template {
	return Template{Source: source}
}

// BuildTemplate builds and compiles a native component document once.
func BuildTemplate(build func(*markup.Builder)) (Template, error) {
	var b markup.Builder
	build(&b)
	return NewDocumentTemplate(b.Document())
}

// NewDocumentTemplate takes ownership of a parsed document without serializing
// or parsing it again. The caller may retain read-only node references but must
// not mutate the document after this call. Embedded styles are extracted just
// as they are for source templates.
func NewDocumentTemplate(document *uinode.Node) (Template, error) {
	if document == nil {
		return Template{}, errors.New("ecs: HTML component document is nil")
	}
	compiled, err := compileHTMLComponentDocument(Surface{Document: document})
	if err != nil {
		return Template{}, err
	}
	return Template{compiled: compiled}, nil
}

// Component is the typed state and props of one HTML component instance.
// Instances must be created with MountComponent so the page runtime can
// attach the type-erased render record used by the HTML component system.
type Component[P, S any] struct {
	Definition *Definition[P, S]
	Props      P
	State      S
	Page       ecs.Entity
	Parent     ecs.Entity
	Key        uint64
}

// Behavior describes the render and event logic of a component.
type Behavior[P, S any] struct {
	Render      func(RenderContext[P, S], *View)
	Mount       func(*ComponentContext[P, S])
	Update      func(*ComponentContext[P, S])
	Unmount     func(*ComponentContext[P, S])
	HandleEvent func(*ComponentEventContext[P, S])
}

// Definition is a compiled, reusable component definition.
type Definition[P, S any] struct {
	Behavior Behavior[P, S]
	runtime  *htmlDefinitionRuntime
	Template Template
	CSS      string
	// ScopedCSS isolates this definition's selectors and template elements.
	ScopedCSS bool
}

// RenderContext is passed by value to Render. Props and State point to the
// component instance; copying the context does not copy its props or state.
type RenderContext[P, S any] struct {
	World     *ecs.World
	Props     *P
	State     *S
	Component ecs.Entity
}

// ComponentContext is passed to component lifecycle callbacks.
type ComponentContext[P, S any] struct {
	World     *ecs.World
	Props     *P
	State     *S
	Component ecs.Entity
}

// ComponentEventContext is passed to a typed component event handler.
type ComponentEventContext[P, S any] struct {
	World            *ecs.World
	Pointer          *PointerEvent
	Props            *P
	State            *S
	Ref              string
	Event            Event
	Component        ecs.Entity
	defaultPrevented bool
	stopPropagation  bool
}

// UpdateState mutates state and schedules one component render for the current
// synchronization pass. Mutating State directly is also supported; this method
// is useful when the update should be explicit at the call site.
func (c *ComponentEventContext[P, S]) UpdateState(update func(*S)) bool {
	if c == nil || c.World == nil || update == nil {
		return false
	}
	component := c.World.GetMut[Component[P, S]](c.Component)
	if component == nil {
		return false
	}
	update(&component.State)
	markHTMLComponentDirty(c.World, c.Component)
	c.State = &component.State
	return true
}

// PreventDefault cancels the component event's default action.
func (c *ComponentEventContext[P, S]) PreventDefault() {
	if c == nil || !c.Event.Cancelable {
		return
	}
	c.defaultPrevented = true
	c.Event.DefaultPrevented = true
}

// StopPropagation consumes the pointer event so it does not reach an HTML
// ancestor callback.
func (c *ComponentEventContext[P, S]) StopPropagation() {
	if c == nil {
		return
	}
	c.stopPropagation = true
	if c.Pointer != nil {
		c.Pointer.Consume()
	}
}

// DefaultPrevented reports whether PreventDefault was called.
func (c *ComponentEventContext[P, S]) DefaultPrevented() bool {
	return c != nil && c.defaultPrevented
}

// Define parses and compiles an HTML component definition.
func Define[P, S any](template Template, cssText string, behavior Behavior[P, S]) (*Definition[P, S], error) {
	compiled := template.compiled
	if compiled == nil {
		var err error
		compiled, err = compileHTMLComponentTemplate(template.Source)
		if err != nil {
			return nil, err
		}
	}
	definition := &Definition[P, S]{Template: template, CSS: cssText, Behavior: behavior}
	definition.CSS = joinHTMLComponentCSS(cssText, compiled.EmbeddedCSS)
	// Keep DOM and stylesheet cleanup with the definition that mounts them.
	// Static pages can then omit both even when they share the sync system.
	definition.runtime = &htmlDefinitionRuntime{template: compiled, detach: detachHTMLComponentView}
	definition.runtime.mountChild = func(world *ecs.World, parent ecs.Entity, slot string, key uint64, values any) (ecs.Entity, error) {
		child := values.(*htmlComponentChildValues[P, S])
		return definition.MountComponentInto(world, parent, slot, child.Props, child.State, key)
	}
	definition.runtime.updateChild = func(world *ecs.World, entity ecs.Entity, values any) {
		// Initial state is used only on mount; keyed updates preserve local state.
		UpdateComponentProps[P, S](world, entity, values.(*htmlComponentChildValues[P, S]).Props)
	}
	definition.runtime.clearChild = func(values any) {
		*values.(*htmlComponentChildValues[P, S]) = htmlComponentChildValues[P, S]{}
	}
	definition.runtime.render = func(world *ecs.World, entity ecs.Entity, instance *htmlComponentInstance) {
		component := world.GetMut[Component[P, S]](entity)
		if component == nil {
			return
		}
		view := &instance.renderView
		*view = View{instance: instance, template: compiled}
		view.reset()
		if behavior.Render != nil {
			behavior.Render(RenderContext[P, S]{
				World: world, Component: entity, Props: &component.Props, State: &component.State,
			}, view)
		}
		reconcileHTMLComponentView(world, entity, instance, view)
	}
	definition.runtime.event = func(world *ecs.World, entity ecs.Entity, ref string, event Event, pointer *PointerEvent) (Event, bool) {
		component := world.GetMut[Component[P, S]](entity)
		if component == nil {
			return event, false
		}
		instance := world.GetMut[htmlComponentInstance](entity)
		if instance == nil {
			return event, false
		}
		if event.Entity == 0 {
			event.Entity = component.Page
		}
		if event.Target == 0 {
			event.Target = entity
		}
		if event.ID == "" {
			event.ID = ref
		}
		context := &ComponentEventContext[P, S]{
			World: world, Component: entity, Ref: ref, Event: event, Pointer: pointer,
			Props: &component.Props, State: &component.State,
		}
		if behavior.HandleEvent != nil {
			behavior.HandleEvent(context)
		}
		markHTMLComponentDirty(world, entity)
		if context.defaultPrevented && pointer != nil {
			pointer.Consume()
		}
		return context.Event, context.stopPropagation
	}
	definition.runtime.mount = func(world *ecs.World, entity ecs.Entity) {
		if behavior.Mount == nil {
			return
		}
		component := world.GetMut[Component[P, S]](entity)
		if component == nil {
			return
		}
		behavior.Mount(&ComponentContext[P, S]{World: world, Component: entity, Props: &component.Props, State: &component.State})
	}
	definition.runtime.update = func(world *ecs.World, entity ecs.Entity) {
		if behavior.Update == nil {
			return
		}
		component := world.GetMut[Component[P, S]](entity)
		if component == nil {
			return
		}
		behavior.Update(&ComponentContext[P, S]{World: world, Component: entity, Props: &component.Props, State: &component.State})
	}
	definition.runtime.unmount = func(world *ecs.World, entity ecs.Entity) {
		if behavior.Unmount == nil {
			return
		}
		component := world.GetMut[Component[P, S]](entity)
		if component == nil {
			return
		}
		behavior.Unmount(&ComponentContext[P, S]{World: world, Component: entity, Props: &component.Props, State: &component.State})
	}
	return definition, nil
}

// DefineScoped creates a component whose template elements and stylesheet
// are isolated by a stable, definition-level scope class.
func DefineScoped[P, S any](template Template, cssText string, behavior Behavior[P, S]) (*Definition[P, S], error) {
	definition, err := Define(template, cssText, behavior)
	if err != nil {
		return nil, err
	}
	scopeClass := htmlComponentScopeClass(template, definition.CSS)
	if definition.CSS != "" {
		definition.CSS, err = css.ScopeStylesheet(definition.CSS, scopeClass)
		if err != nil {
			return nil, errutil.Wrap("ecs: scope HTML component CSS: ", err)
		}
	}
	definition.ScopedCSS = true
	definition.runtime.scopeClass = scopeClass
	return definition, nil
}

// DefineScopedChild compiles content in its parent's CSS scope. The parent
// retains the stylesheet, so replacing child templates does not republish CSS.
func (parent *Definition[P, S]) DefineScopedChild[CP, CS any](template Template, behavior Behavior[CP, CS]) (*Definition[CP, CS], error) {
	if parent == nil || !parent.ScopedCSS || parent.runtime == nil {
		return nil, errors.New("ecs: scoped HTML child requires a scoped parent")
	}
	definition, err := Define(template, "", behavior)
	if err != nil {
		return nil, err
	}
	definition.ScopedCSS = true
	definition.runtime.scopeClass = parent.runtime.scopeClass
	return definition, nil
}

func htmlComponentScopeClass(template Template, cssText string) string {
	hash := fnv.New32a()
	if template.compiled == nil {
		_, _ = hash.Write([]byte(template.Source))
	} else {
		// Attributes already iterate in name order, keeping document scopes stable.
		var visit func(*uinode.Node)
		visit = func(node *uinode.Node) {
			_, _ = hash.Write([]byte{byte(node.Type)})
			_, _ = hash.Write([]byte(node.Data))
			_, _ = hash.Write([]byte{0})
			for name, value := range node.SortedAttributes() {
				_, _ = hash.Write([]byte(name))
				_, _ = hash.Write([]byte{0})
				_, _ = hash.Write([]byte(value))
				_, _ = hash.Write([]byte{0})
			}
			_, _ = hash.Write([]byte{0})
			for _, child := range node.Children {
				visit(child)
			}
			_, _ = hash.Write([]byte{0xff})
		}
		visit(template.compiled.Root)
	}
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write([]byte(cssText))
	return "onix-scope-" + errutil.Hex(uint64(hash.Sum32()), 8)
}

// View writes dynamic values into the component's next VDOM buffer.
// References come from data-ref attributes in the compiled template.
type View struct {
	instance *htmlComponentInstance
	template *htmlComponentTemplate
	patch    bool
}

// PatchBindings updates only the Text, Attr, RemoveAttr and Keyed bindings
// written by this render. Omitted bindings retain their ownership. Events and
// component lists require an ordinary render.
func (v *View) PatchBindings() { v.patch = true }

// VNodeAttribute is one attribute on a keyed VNode child.
type VNodeAttribute struct {
	Name  string
	Value string
}

// VNode describes one keyed element child. Children may contain nested
// keyed elements and are reconciled in place with the same DOM identity rules.
type VNode struct {
	Tag        string
	Text       string
	Attributes []VNodeAttribute
	Children   []VNode
	Key        uint64
}

// ComponentVNode describes one typed child component in a component VDOM.
// Values are snapshots; mount/update operations are shared by the definition.
type ComponentVNode struct {
	values     any
	definition *htmlDefinitionRuntime
	Key        uint64
	owned      bool // Only the View's private buffers may reuse this payload.
}

type htmlComponentChildValues[P, S any] struct {
	Props P
	State S
}

// ComponentChild creates a keyed child component VNode for a slot.
func (definition *Definition[P, S]) ComponentChild(key uint64, props P, state S) ComponentVNode {
	child := ComponentVNode{Key: key}
	if definition != nil && definition.runtime != nil {
		child.definition = definition.runtime
		child.values = &htmlComponentChildValues[P, S]{Props: props, State: state}
	}
	return child
}

// AppendComponentChild appends a typed child directly to a View slot for this
// render. The slot owns its parameter buffers and reuses them on later renders.
// Call order determines child order; omitting a child on a render unmounts it.
func (v *View) AppendComponentChild[P, S any](slot string, key uint64, definition *Definition[P, S], props P, state S) bool {
	if definition == nil || definition.runtime == nil || !v.componentSlot(slot) {
		return false
	}
	list := v.instance.Next.ComponentChildren[slot]
	nodes := list.Values
	index := len(nodes)
	if index == cap(nodes) {
		nodes = append(nodes, ComponentVNode{})
	} else {
		nodes = nodes[:index+1]
	}
	node := &nodes[index]
	var values *htmlComponentChildValues[P, S]
	if node.owned {
		values, _ = node.values.(*htmlComponentChildValues[P, S])
	}
	if values == nil {
		values = &htmlComponentChildValues[P, S]{}
	}
	*values = htmlComponentChildValues[P, S]{Props: props, State: state}
	*node = ComponentVNode{Key: key, definition: definition.runtime, values: values, owned: true}
	list.Values = nodes
	v.instance.Next.ComponentChildren[slot] = list
	return true
}

func (n *ComponentVNode) reset() {
	if !n.owned {
		*n = ComponentVNode{}
		return
	}
	if n.definition != nil {
		n.definition.clearChild(n.values)
	}
	n.Key, n.definition = 0, nil
}

// TextVNode creates a keyed text-bearing element node.
func TextVNode(key uint64, tag, text string) VNode {
	return VNode{Key: key, Tag: tag, Text: text}
}

// VNodeElement creates a keyed element with nested VNode children.
func VNodeElement(key uint64, tag string, attributes []VNodeAttribute, children []VNode) VNode {
	return VNode{Key: key, Tag: tag, Attributes: attributes, Children: children}
}

// Text updates a text binding identified by data-ref.
func (v *View) Text(ref, value string) bool {
	if v == nil || v.instance == nil || !v.template.hasRef(ref) {
		return false
	}
	v.instance.Next.Texts.set(ref, value)
	return true
}

// Attr updates an element attribute binding identified by data-ref.
func (v *View) Attr(ref, name, value string) bool {
	if v == nil || v.instance == nil || !v.template.hasRef(ref) || strings.TrimSpace(name) == "" {
		return false
	}
	key := htmlComponentAttrKey{Ref: ref, Name: strings.ToLower(strings.TrimSpace(name))}
	v.instance.Next.Attrs.set(key, htmlComponentAttrValue{Value: value})
	return true
}

// RemoveAttr removes an element attribute from a dynamic binding.
func (v *View) RemoveAttr(ref, name string) bool {
	if v == nil || v.instance == nil || !v.template.hasRef(ref) || strings.TrimSpace(name) == "" {
		return false
	}
	key := htmlComponentAttrKey{Ref: ref, Name: strings.ToLower(strings.TrimSpace(name))}
	v.instance.Next.Attrs.set(key, htmlComponentAttrValue{Removed: true})
	return true
}

// Event enables a browser-style event binding identified by data-ref. Pointer
// clicks are delivered during input dispatch; native control events are
// delivered from the retained HTML event stream before the next render pass.
func (v *View) Event(ref string, kind EventKind) bool {
	if v == nil || v.instance == nil || !v.template.hasRef(ref) || !htmlComponentEventKindSupported(kind) {
		return false
	}
	v.instance.Next.Events.set(htmlComponentEventKey{Ref: ref, Kind: kind}, struct{}{})
	return true
}

func htmlComponentEventKindSupported(kind EventKind) bool {
	switch kind {
	case EventClick, EventBeforeInput, EventInput, EventChange,
		EventSubmit, EventReset, EventFocus, EventBlur:
		return true
	default:
		return false
	}
}

// Keyed reconciles element children under a data-ref container. Existing DOM
// nodes are matched by Key and moved in place, preserving their DOM identity.
func (v *View) Keyed(ref string, nodes []VNode) bool {
	if v == nil || v.instance == nil || !v.template.hasRef(ref) {
		return false
	}
	list := v.instance.Keyed[ref]
	if list == nil {
		list = &htmlComponentKeyedList{}
		v.instance.Keyed.set(ref, list)
	}
	list.Pending.Values = append(list.Pending.Values[:0], nodes...)
	list.Pending.Active = true
	return true
}

// Components declares keyed child component instances rendered into a slot.
// Omitting a slot on a later render unmounts its previous children.
func (v *View) Components(slot string, nodes []ComponentVNode) bool {
	if !v.componentSlot(slot) {
		return false
	}
	list := v.instance.Next.ComponentChildren[slot]
	values := list.Values[:0]
	values = append(values, nodes...)
	// A replacement may shorten a slot already populated by AppendComponentChild.
	for index := len(values); index < cap(values); index++ {
		values[:cap(values)][index].reset()
	}
	list.Values = values
	v.instance.Next.ComponentChildren[slot] = list
	return true
}

func (v *View) componentSlot(slot string) bool {
	if v == nil || v.instance == nil {
		return false
	}
	if v.instance.Next.ComponentChildren[slot].Active {
		return true
	}
	if !v.template.hasRef(slot) {
		return false
	}
	if v.instance.ComponentChildren == nil {
		v.instance.ComponentChildren = make(map[string]*htmlComponentChildList)
	}
	if v.instance.ComponentChildren[slot] == nil {
		v.instance.ComponentChildren[slot] = &htmlComponentChildList{}
	}
	if v.instance.Next.ComponentChildren == nil {
		v.instance.Next.ComponentChildren = make(map[string]htmlComponentVNodeList[ComponentVNode])
	}
	list := v.instance.Next.ComponentChildren[slot]
	list.Active = true
	v.instance.Next.ComponentChildren[slot] = list
	return true
}

type htmlDefinitionRuntime struct {
	mountChild  func(*ecs.World, ecs.Entity, string, uint64, any) (ecs.Entity, error)
	updateChild func(*ecs.World, ecs.Entity, any)
	clearChild  func(any)
	template    *htmlComponentTemplate
	render      func(*ecs.World, ecs.Entity, *htmlComponentInstance)
	event       func(*ecs.World, ecs.Entity, string, Event, *PointerEvent) (Event, bool)
	mount       func(*ecs.World, ecs.Entity)
	update      func(*ecs.World, ecs.Entity)
	unmount     func(*ecs.World, ecs.Entity)
	detach      func(*ecs.World, ecs.Entity, *htmlComponentInstance)
	scopeClass  string
}

type htmlComponentInstance struct {
	Next              htmlComponentVNodeState
	Current           htmlComponentVNodeState
	Keyed             htmlComponentMap[string, *htmlComponentKeyedList]
	ComponentChildren map[string]*htmlComponentChildList
	Definition        *htmlDefinitionRuntime
	Refs              map[string]*uinode.Node
	EventNodes        htmlComponentMap[htmlComponentEventKey, *uinode.Node]
	renderView        View
	Roots             []*uinode.Node
	Children          []ecs.Entity
	Key               uint64
	Parent            ecs.Entity
	Page              ecs.Entity
	Dirty             bool
	queued            bool
	Mounted           bool
	ChildrenPending   bool
	Rendering         bool
	Unmounting        bool
	UnmountPending    bool
}

type htmlComponentVNodeState struct {
	Texts             htmlComponentMap[string, string]
	Attrs             htmlComponentMap[htmlComponentAttrKey, htmlComponentAttrValue]
	Events            htmlComponentMap[htmlComponentEventKey, struct{}]
	ComponentChildren map[string]htmlComponentVNodeList[ComponentVNode]
}

// Optional bindings allocate on their first write and keep storage across renders.
type htmlComponentMap[K comparable, V any] map[K]V

func (values *htmlComponentMap[K, V]) set(key K, value V) {
	if *values == nil {
		*values = make(htmlComponentMap[K, V])
	}
	(*values)[key] = value
}

type htmlComponentAttrValue struct {
	Value   string
	Removed bool
}

type htmlComponentVNodeList[T VNode | ComponentVNode] struct {
	Values []T
	Active bool
}

type htmlComponentAttrKey struct {
	Ref  string
	Name string
}

type htmlComponentAttributeNamesScratch struct{}
type htmlComponentRemovedRootsScratch struct{}
type htmlComponentRemovedParentsScratch struct{}

type htmlComponentEventKey struct {
	Ref  string
	Kind EventKind
}

type htmlComponentEventBinding struct {
	Ref       string
	Kind      EventKind
	Component ecs.Entity
}

type htmlComponentKeyedItem struct {
	Node *uinode.Node
	Key  uint64
}

type htmlComponentKeyedList struct {
	Children map[*uinode.Node]*htmlComponentVNodeChildren
	Nodes    map[*uinode.Node]bool
	Anchor   *uinode.Node
	htmlComponentVNodeChildren
	Pending htmlComponentVNodeList[VNode]
}

type htmlComponentChildItem struct {
	Definition *htmlDefinitionRuntime
	Key        uint64
	Entity     ecs.Entity
}

type htmlComponentChildList struct {
	Index   htmlComponentDiffIndex
	Nodes   map[*uinode.Node]bool
	Items   []htmlComponentChildItem
	Scratch []htmlComponentChildItem
	roots   []*uinode.Node
}

type htmlComponentVNodeChildren struct {
	Index   htmlComponentDiffIndex
	Removed map[*uinode.Node]struct{}
	Items   []htmlComponentKeyedItem
	Scratch []htmlComponentKeyedItem
}

// The upper bits hold the previous position plus one; low bits distinguish
// duplicate input keys from old nodes actually reused by this commit.
type htmlComponentDiffIndex struct {
	values    map[uint64]uint64
	retention *htmlDiffRetention
}

type htmlDiffRetention struct {
	usage reuse.Retention
	peak  int
}

const (
	htmlComponentKeySeen uint64 = 1 << iota
	htmlComponentKeyUsed
)

// Stable commits skip the diff, but still count towards retiring a peak.
// The index and the list's other workspaces grow with the same population.
func (index *htmlComponentDiffIndex) trim(size int) bool {
	peak := len(index.values)
	if index.retention == nil {
		if peak <= 64 {
			return false
		}
		index.retention = &htmlDiffRetention{}
	}
	r := index.retention
	r.peak = max(r.peak, peak)
	if r.usage.TrimCapacity(r.peak, size, 64) == 0 {
		return false
	}
	*index = htmlComponentDiffIndex{}
	return true
}

func (list *htmlComponentVNodeChildren) trim(size int) bool {
	if !list.Index.trim(size) {
		return false
	}
	list.Items = reuse.Compact(list.Items, 64)
	list.Scratch, list.Removed = nil, nil
	return true
}

func (index *htmlComponentDiffIndex) reset(size int) {
	if index.values == nil {
		index.values = make(map[uint64]uint64, size)
	} else {
		clear(index.values)
	}
}

type htmlComponentTemplate struct {
	Root        *uinode.Node
	Refs        map[string]struct{}
	EmbeddedCSS string
}

func compileHTMLComponentTemplate(source string) (*htmlComponentTemplate, error) {
	return compileHTMLComponentDocument(Surface{Value: source})
}

func compileHTMLComponentDocument(value Surface) (*htmlComponentTemplate, error) {
	result := &htmlComponentTemplate{Refs: make(map[string]struct{})}
	var duplicate string
	root, embeddedCSS, err := prepareHTMLDocument(value, func(node *uinode.Node) {
		if ref, ok := node.Attr("data-ref"); ok && ref != "" && duplicate == "" {
			if _, exists := result.Refs[ref]; exists {
				duplicate = ref
			} else {
				result.Refs[ref] = struct{}{}
			}
		}
	})
	if err != nil {
		return nil, errutil.Wrap("ecs: parse HTML component template: ", err)
	}
	if duplicate != "" {
		return nil, errutil.Quoted("ecs: duplicate HTML component data-ref ", duplicate)
	}
	result.Root, result.EmbeddedCSS = root, strings.Join(embeddedCSS, "\n")
	return result, nil
}

func (t *htmlComponentTemplate) hasRef(ref string) bool {
	if t == nil {
		return false
	}
	_, ok := t.Refs[ref]
	return ok
}

func joinHTMLComponentCSS(cssText, embedded string) string {
	if cssText == "" {
		return embedded
	}
	if embedded == "" {
		return cssText
	}
	return cssText + "\n" + embedded
}

// MountComponent appends a component's template roots to a page HTML
// document and creates the typed ECS component instance.
func (definition *Definition[P, S]) MountComponent(world *ecs.World, page ecs.Entity, props P, state S, key uint64) (ecs.Entity, error) {
	return definition.mountHTMLComponentAt(world, page, 0, nil, props, state, key, nil)
}

// HydrateComponent adopts one matching component root sequence already
// retained by the page DOM. The sequence must be unique among the page's
// direct children; dynamic values are reconciled on the first Sync pass.
func (definition *Definition[P, S]) HydrateComponent(world *ecs.World, page ecs.Entity, props P, state S, key uint64) (ecs.Entity, error) {
	return definition.hydrateHTMLComponentAt(world, page, 0, nil, props, state, key)
}

// MountComponentInto mounts a child component into a data-ref element of
// an existing component. The child remains an independent ECS entity while
// its roots participate in the parent's DOM subtree.
func (definition *Definition[P, S]) MountComponentInto(world *ecs.World, parent ecs.Entity, slot string, props P, state S, key uint64) (ecs.Entity, error) {
	if world == nil || parent == 0 {
		return 0, errors.New("ecs: HTML component parent is invalid")
	}
	parentInstance, ok := world.Get[htmlComponentInstance](parent)
	if !ok || parentInstance.Page == 0 {
		return 0, errors.New("ecs: entity " + strconv.FormatUint(uint64(parent), 10) + " is not an HTML component")
	}
	slotNode := parentInstance.Refs[slot]
	if slotNode == nil || slotNode.Type != uinode.ElementNode {
		return 0, errors.New("ecs: HTML component slot " + strconv.Quote(slot) + " is missing")
	}
	return definition.mountHTMLComponentAt(world, parentInstance.Page, parent, slotNode, props, state, key, nil)
}

// HydrateComponentInto adopts one matching child root sequence already
// present in a component slot. It preserves the existing DOM node identity.
func (definition *Definition[P, S]) HydrateComponentInto(world *ecs.World, parent ecs.Entity, slot string, props P, state S, key uint64) (ecs.Entity, error) {
	if world == nil || parent == 0 {
		return 0, errors.New("ecs: HTML component parent is invalid")
	}
	parentInstance, ok := world.Get[htmlComponentInstance](parent)
	if !ok || parentInstance.Page == 0 {
		return 0, errors.New("ecs: entity " + strconv.FormatUint(uint64(parent), 10) + " is not an HTML component")
	}
	slotNode := parentInstance.Refs[slot]
	if slotNode == nil || slotNode.Type != uinode.ElementNode {
		return 0, errors.New("ecs: HTML component slot " + strconv.Quote(slot) + " is missing")
	}
	return definition.hydrateHTMLComponentAt(world, parentInstance.Page, parent, slotNode, props, state, key)
}

func (definition *Definition[P, S]) hydrateHTMLComponentAt(world *ecs.World, page, parent ecs.Entity, slotNode *uinode.Node, props P, state S, key uint64) (ecs.Entity, error) {
	if world == nil {
		return 0, errors.New("ecs: HTML component world is nil")
	}
	if definition == nil || definition.runtime == nil || definition.runtime.template == nil {
		return 0, errors.New("ecs: HTML component definition is nil")
	}
	if err := definition.ensureHTMLDefinitionScope(); err != nil {
		return 0, err
	}
	root, err := Root(world, page)
	if err != nil {
		return 0, err
	}
	container := root.node
	if parent != 0 {
		if slotNode == nil || !slotNode.Within(root.node) {
			return 0, errors.New("ecs: HTML component slot is detached")
		}
		container = slotNode
	}
	roots, err := findHTMLComponentHydrationRoots(container, definition.runtime.template.Root.Children)
	if err != nil {
		return 0, err
	}
	return definition.mountHTMLComponentAt(world, page, parent, container, props, state, key, roots)
}

func (definition *Definition[P, S]) mountHTMLComponentAt(world *ecs.World, page, parent ecs.Entity, slotNode *uinode.Node, props P, state S, key uint64, adoptedRoots []*uinode.Node) (ecs.Entity, error) {
	if world == nil {
		return 0, errors.New("ecs: HTML component world is nil")
	}
	if definition == nil || definition.runtime == nil || definition.runtime.template == nil {
		return 0, errors.New("ecs: HTML component definition is nil")
	}
	if err := definition.ensureHTMLDefinitionScope(); err != nil {
		return 0, err
	}
	root, err := Root(world, page)
	if err != nil {
		return 0, err
	}
	mountParent := root.node
	if parent != 0 {
		if slotNode == nil || !slotNode.Within(root.node) {
			return 0, errors.New("ecs: HTML component slot is detached")
		}
		mountParent = slotNode
	}
	instance := htmlComponentInstance{
		Page: page, Parent: parent, Key: key, Definition: definition.runtime,
	}
	if len(definition.runtime.template.Refs) != 0 {
		instance.Refs = make(map[string]*uinode.Node, len(definition.runtime.template.Refs))
	}
	if adoptedRoots != nil {
		for _, root := range adoptedRoots {
			instance.Roots = append(instance.Roots, root)
			prepareHTMLComponentSubtree(root, definition.runtime.scopeClass, instance.Refs)
		}
	} else {
		var nodes uinode.Arena
		for _, child := range definition.runtime.template.Root.Children {
			clone := nodes.Clone(child)
			mountParent.AppendChild(clone)
			instance.Roots = append(instance.Roots, clone)
			prepareHTMLComponentSubtree(clone, definition.runtime.scopeClass, instance.Refs)
		}
	}
	bundle := ecs.NewBundle(3)
	ancestor := parent
	if ancestor == 0 {
		ancestor = page
	}
	bundle.Put(scene.Parent{Entity: ancestor})
	bundle.Put(Component[P, S]{Definition: definition, Props: props, State: state, Page: page, Parent: parent, Key: key})
	bundle.Put(instance)
	entity := world.Spawn(bundle)
	if err := attachHTMLComponentCSS(world, page, definition.runtime, definition.CSS); err != nil {
		world.Despawn(entity)
		return 0, err
	}
	if pageState := world.GetMut[htmlRenderState](page); pageState != nil {
		pageState.IndexDirty = true
		pageState.Revision++
	}
	if parent != 0 {
		if parentInstance := world.GetMut[htmlComponentInstance](parent); parentInstance != nil {
			parentInstance.Children = append(parentInstance.Children, entity)
		}
	}
	markHTMLComponentDirty(world, entity)
	definition.runtime.mount(world, entity)
	return entity, nil
}

func findHTMLComponentHydrationRoots(container *uinode.Node, templates []*uinode.Node) ([]*uinode.Node, error) {
	if container == nil || container.Type != uinode.ElementNode && container.Type != uinode.DocumentNode {
		return nil, errors.New("ecs: HTML hydration container is invalid")
	}
	if len(templates) == 0 {
		return nil, errors.New("ecs: HTML hydration template has no root nodes")
	}
	matchStart := -1
	for start := 0; start+len(templates) <= len(container.Children); start++ {
		matched := true
		for index, template := range templates {
			if !htmlComponentHydrationRootMatches(container.Children[start+index], template) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		if matchStart >= 0 {
			return nil, errors.New("ecs: HTML hydration template matches multiple root sequences")
		}
		matchStart = start
	}
	if matchStart < 0 {
		return nil, errors.New("ecs: HTML hydration template does not match retained DOM")
	}
	return container.Children[matchStart : matchStart+len(templates)], nil
}

func htmlComponentHydrationRootMatches(actual, template *uinode.Node) bool {
	if actual == nil || template == nil || actual.Type != template.Type {
		return false
	}
	if actual.Type != uinode.ElementNode {
		return actual.Data == template.Data
	}
	if !strings.EqualFold(actual.Data, template.Data) {
		return false
	}
	templateRef, templateHasRef := template.Attr("data-ref")
	if !templateHasRef {
		return true
	}
	actualRef, actualHasRef := actual.Attr("data-ref")
	return actualHasRef && actualRef == templateRef
}

func (definition *Definition[P, S]) ensureHTMLDefinitionScope() error {
	if definition == nil || !definition.ScopedCSS || definition.runtime == nil {
		return nil
	}
	if definition.runtime.scopeClass != "" {
		return nil
	}
	scopeClass := htmlComponentScopeClass(definition.Template, definition.CSS)
	if definition.CSS != "" {
		cssText, err := css.ScopeStylesheet(definition.CSS, scopeClass)
		if err != nil {
			return errutil.Wrap("ecs: scope HTML component CSS: ", err)
		}
		definition.CSS = cssText
	}
	definition.runtime.scopeClass = scopeClass
	return nil
}

// UpdateComponentProps replaces typed props and schedules a render.
func UpdateComponentProps[P, S any](world *ecs.World, entity ecs.Entity, props P) bool {
	component := world.GetMut[Component[P, S]](entity)
	if component == nil {
		return false
	}
	component.Props = props
	markHTMLComponentDirty(world, entity)
	return true
}

// UpdateComponentState applies a typed state update and schedules a render.
func UpdateComponentState[P, S any](world *ecs.World, entity ecs.Entity, update func(*S)) bool {
	if update == nil {
		return false
	}
	component := world.GetMut[Component[P, S]](entity)
	if component == nil {
		return false
	}
	update(&component.State)
	markHTMLComponentDirty(world, entity)
	return true
}

// UnmountComponent removes the component roots, bindings, and ECS entity.
func UnmountComponent(world *ecs.World, entity ecs.Entity) bool {
	return unmountComponent(world, entity, false)
}

func unmountComponent(world *ecs.World, entity ecs.Entity, detached bool) bool {
	if world == nil || entity == 0 {
		return false
	}
	instance := world.GetMut[htmlComponentInstance](entity)
	if instance == nil {
		return false
	}
	if instance.Unmounting {
		return false
	}
	if instance.Rendering {
		instance.UnmountPending = true
		return true
	}
	instance.Unmounting = true
	if instance.Definition != nil && instance.Definition.unmount != nil {
		instance.Definition.unmount(world, entity)
		instance = world.GetMut[htmlComponentInstance](entity)
		if instance == nil {
			return false
		}
	}
	for len(instance.Children) > 0 {
		index := len(instance.Children) - 1
		child := instance.Children[index]
		instance.Children = instance.Children[:index]
		unmountComponent(world, child, true)
		// Callbacks and ECS row removal can move the parent instance.
		instance = world.GetMut[htmlComponentInstance](entity)
		if instance == nil {
			return false
		}
	}
	if def := instance.Definition; def != nil && def.detach != nil {
		def.detach(world, entity, instance)
	}
	if !detached && instance.Parent != 0 {
		if parent := world.GetMut[htmlComponentInstance](instance.Parent); parent != nil {
			for index, child := range parent.Children {
				if child != entity {
					continue
				}
				copy(parent.Children[index:], parent.Children[index+1:])
				parent.Children[len(parent.Children)-1] = 0
				parent.Children = parent.Children[:len(parent.Children)-1]
				break
			}
		}
	}
	return world.Despawn(entity)
}

func detachHTMLComponentView(world *ecs.World, entity ecs.Entity, instance *htmlComponentInstance) {
	for key := range instance.Current.Events {
		removeHTMLComponentEventBinding(world, instance.Page, instance.EventNodes[key], key, entity)
	}
	removeHTMLComponentRoots(world, instance.Page, instance.Roots)
	_ = detachHTMLComponentCSS(world, instance.Page, instance.Definition)
}

// Root removal follows lifecycle callbacks. Filter each affected sibling list
// once and synchronize its text and resource mutations after all removals.
func removeHTMLComponentRoots(world *ecs.World, owner ecs.Entity, roots []*uinode.Node) {
	removed := world.FrameScratchMap[htmlComponentRemovedRootsScratch, *uinode.Node, struct{}]()
	parents := world.FrameScratchMap[htmlComponentRemovedParentsScratch, *uinode.Node, struct{}]()
	defer clear(removed)
	defer clear(parents)
	for _, node := range roots {
		if node != nil && node.Parent != nil {
			removed[node] = struct{}{}
			parents[node.Parent] = struct{}{}
		}
	}
	state := world.GetMut[htmlRenderState](owner)
	for parent := range parents {
		parentNode := Node{world: world, owner: owner, node: parent}
		kind := parentNode.structureMutationKind(nil)
		count := len(parent.Children)
		parent.KeepChildren(func(child *uinode.Node) bool {
			if _, remove := removed[child]; !remove {
				return true
			}
			state.trackDetached(child)
			if kind&htmlMutationDefinitions == 0 && htmlSubtreeDefinesFilter(child) {
				kind |= htmlMutationDefinitions
			}
			return false
		})
		if len(parent.Children) != count {
			element.SynchronizeTextContent(parent)
			parentNode.markMutation(kind)
		}
	}
}

func addHTMLComponentEventBinding(world *ecs.World, page ecs.Entity, binding htmlComponentEventBinding, node *uinode.Node) {
	if world == nil || page == 0 || node == nil {
		return
	}
	state := world.GetMut[htmlRenderState](page)
	if state == nil {
		return
	}
	entry := state.NodeEvents[node]
	entry.Components = append(entry.Components, binding)
	setHTMLNodeEventBinding(world, page, state, node, entry, binding.Kind == EventClick)
}

func removeHTMLComponentEventBinding(world *ecs.World, page ecs.Entity, node *uinode.Node, key htmlComponentEventKey, component ecs.Entity) {
	if world == nil || page == 0 || node == nil {
		return
	}
	state := world.GetMut[htmlRenderState](page)
	if state == nil {
		return
	}
	entry := state.NodeEvents[node]
	for index, binding := range entry.Components {
		if binding.Component != component || binding.Ref != key.Ref || binding.Kind != key.Kind {
			continue
		}
		if *world.FrameValue[htmlComponentDispatchTag, int]() != 0 {
			entry.Components = slices.Clone(entry.Components)
		}
		entry.Components = slices.Delete(entry.Components, index, index+1)
		setHTMLNodeEventBinding(world, page, state, node, entry, binding.Kind == EventClick)
		return
	}
}

// SyncComponentsSystem renders dirty components before the HTML layout
// system runs. SyncSystem calls it internally, so applications normally
// only need to register the existing HTML system.
func SyncComponentsSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "sync_html_components"
	}
	return ecs.SystemConfig{Name: name, System: syncHTMLComponents}
}

type htmlComponentEventReaderTag struct{}
type htmlComponentPendingTag struct{}
type htmlComponentDirtyTag struct{}

type htmlComponentPending struct {
	Entities []ecs.Entity
}

func syncHTMLComponents(context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	world := context.World
	reader := context.Local[htmlComponentEventReaderTag, ecs.MessageReader[Event]]()
	for event := range reader.All(world) {
		if htmlComponentMessageEvent(event.Kind) {
			*event = dispatchHTMLComponentAction(world, *event)
		}
	}
	pending := context.Local[htmlComponentPendingTag, htmlComponentPending]()
	queue := world.FrameValue[htmlComponentDirtyTag, htmlComponentPending]()
	// Snapshot this pass. Changes made by rendering wait for the next sync;
	// inactive and out-of-scope components keep their place in the dirty queue.
	pending.Entities, queue.Entities = queue.Entities, pending.Entities[:0]
	for _, entity := range pending.Entities {
		instance := world.GetRef[htmlComponentInstance](entity)
		if instance == nil {
			continue
		}
		if !instance.Dirty || instance.Definition == nil {
			instance.queued = false
			continue
		}
		if !world.InQueryScope(entity) || !scene.IsActive(world, entity) {
			queue.Entities = append(queue.Entities, entity)
			continue
		}
		instance.queued = false
		renderDirtyHTMLComponent(world, entity)
	}
	pending.Entities = pending.Entities[:0]
	return nil
}

func renderDirtyHTMLComponent(world *ecs.World, entity ecs.Entity) {
	instance := world.GetMut[htmlComponentInstance](entity)
	if instance == nil || !instance.Dirty || instance.Definition == nil || !world.IsAlive(entity) || !scene.IsActive(world, entity) {
		return
	}
	renderHTMLComponent(world, entity, instance)
}

func renderHTMLComponent(world *ecs.World, entity ecs.Entity, instance *htmlComponentInstance) {
	if world == nil || instance == nil || instance.Definition == nil || instance.Rendering || !world.IsAlive(entity) {
		return
	}
	instance.Rendering = true
	instance.Dirty = false
	if instance.Mounted && instance.Definition.update != nil {
		instance.Definition.update(world, entity)
	}
	if instance.UnmountPending {
		instance.Rendering = false
		instance.UnmountPending = false
		UnmountComponent(world, entity)
		return
	}
	if world.IsAlive(entity) && instance.Definition.render != nil {
		instance.Definition.render(world, entity, instance)
	}
	if !world.IsAlive(entity) {
		return
	}
	if instance.UnmountPending {
		instance.Rendering = false
		instance.UnmountPending = false
		UnmountComponent(world, entity)
		return
	}
	instance.Rendering = false
	instance.Mounted = true
	if instance.ChildrenPending {
		instance.ChildrenPending = false
		reconcileHTMLComponentChildrenVNodes(world, entity, instance)
	}
}

func htmlComponentMessageEvent(kind EventKind) bool {
	switch kind {
	case EventClick, EventBeforeInput, EventSubmit, EventReset:
		return false
	default:
		return true
	}
}

func dispatchHTMLComponentAction(world *ecs.World, event Event) Event {
	if world == nil || event.Entity == 0 || !scene.IsActive(world, event.Entity) || !htmlComponentEventKindSupported(event.Kind) {
		return event
	}
	node := htmlComponentEventNode(world, &event)
	if node == nil {
		return event
	}
	for current := node; current != nil; current = current.Parent {
		var stopped bool
		event, stopped = dispatchHTMLNodeComponentEvents(world, event.Entity, current, event, nil)
		if stopped || !event.Bubbles {
			break
		}
	}
	return event
}

type htmlComponentDispatchTag struct{}

func dispatchHTMLNodeComponentEvents(world *ecs.World, owner ecs.Entity, node *uinode.Node, event Event, pointer *PointerEvent) (Event, bool) {
	state := world.GetRef[htmlRenderState](owner)
	if state == nil || !node.Within(state.Root) {
		return event, true
	}
	bindings := state.NodeEvents[node].Components
	if len(bindings) == 0 {
		return event, false
	}
	depth := world.FrameValue[htmlComponentDispatchTag, int]()
	*depth++
	defer func() { *depth-- }()
	for _, binding := range bindings {
		if binding.Kind != event.Kind {
			continue
		}
		instance := world.GetRef[htmlComponentInstance](binding.Component)
		if instance == nil || instance.Definition == nil || instance.Definition.event == nil || instance.Unmounting {
			continue
		}
		var stopped bool
		event, stopped = instance.Definition.event(world, binding.Component, binding.Ref, event, pointer)
		if stopped || pointer != nil && pointer.Handled || !world.IsAlive(owner) {
			return event, true
		}
	}
	return event, false
}

func htmlComponentEventNode(world *ecs.World, event *Event) *uinode.Node {
	var node *uinode.Node
	if event.Target != 0 {
		if child, ok := world.Get[htmlChild](event.Target); ok {
			node = child.Node
		}
	}
	if node == nil && event.Entity != 0 && event.ID != "" {
		if state := world.GetMut[htmlRenderState](event.Entity); state != nil {
			node = lookupHTMLNode(state, event.ID)
		}
	}
	// Submit is dispatched on the form owner, including external submitters.
	if node != nil && event.Kind == EventSubmit && node.Data != "form" {
		return world.GetMut[htmlRenderState](event.Entity).formOwner(node)
	}
	return node
}

func markHTMLComponentDirty(world *ecs.World, entity ecs.Entity) {
	if instance := world.GetRef[htmlComponentInstance](entity); instance != nil {
		instance.Dirty = true
		if !instance.queued {
			instance.queued = true
			queue := world.FrameValue[htmlComponentDirtyTag, htmlComponentPending]()
			queue.Entities = append(queue.Entities, entity)
		}
	}
}

func (s *htmlComponentVNodeState) reset() {
	clear(s.Texts)
	clear(s.Attrs)
	clear(s.Events)
	for slot, list := range s.ComponentChildren {
		for index := range cap(list.Values) {
			list.Values[:cap(list.Values)][index].reset()
		}
		list.Values, list.Active = list.Values[:0], false
		s.ComponentChildren[slot] = list
	}
}

func (v *View) reset() {
	if v == nil || v.instance == nil {
		return
	}
	v.instance.Next.reset()
	for _, list := range v.instance.Keyed {
		list.resetPending()
	}
}

func (list *htmlComponentKeyedList) resetPending() {
	if list.Pending.Active {
		clear(list.Pending.Values[:cap(list.Pending.Values)])
		list.Pending.Values, list.Pending.Active = list.Pending.Values[:0], false
	}
}

func reconcileHTMLComponentView(world *ecs.World, entity ecs.Entity, instance *htmlComponentInstance, view *View) {
	if world == nil || instance == nil || view == nil {
		return
	}
	if view.patch {
		if len(instance.Next.Events) != 0 {
			panic("html: PatchBindings render cannot write events")
		}

		for _, list := range instance.Next.ComponentChildren {
			if list.Active {
				panic("html: PatchBindings render cannot reconcile components")
			}
		}
		for ref, value := range instance.Next.Texts {
			if old, ok := instance.Current.Texts[ref]; !ok || old != value {
				if node := instance.Refs[ref]; node != nil {
					Node{world: world, owner: instance.Page, node: node}.SetText(value)
				}
				instance.Current.Texts.set(ref, value)
			}
		}
		for key, value := range instance.Next.Attrs {
			if node := instance.Refs[key.Ref]; node != nil {
				if value.Removed {
					removeHTMLComponentAttribute(world, instance, node, key.Name)
				} else if old, ok := instance.Current.Attrs[key]; !ok || old != value {
					setHTMLComponentAttribute(world, instance, node, key.Name, value.Value)
				}
			}
			instance.Current.Attrs.set(key, value)
		}
		for ref, list := range instance.Keyed {
			if !list.Pending.Active {
				continue
			}
			if node := instance.Refs[ref]; node != nil {
				reconcileHTMLComponentKeyedList(world, instance.Page, node, list, list.Pending.Values, instance.Definition.scopeClass)
			}
			list.resetPending()
		}
		instance.Next.reset()
		return
	}
	for ref, oldValue := range instance.Current.Texts {
		if _, present := instance.Next.Texts[ref]; !present {
			if node := instance.Refs[ref]; node != nil {
				Node{world: world, owner: instance.Page, node: node}.SetText("")
			}
			delete(instance.Current.Texts, ref)
			_ = oldValue
		}
	}
	for ref, value := range instance.Next.Texts {
		if old, present := instance.Current.Texts[ref]; present && old == value {
			continue
		}
		if node := instance.Refs[ref]; node != nil {
			Node{world: world, owner: instance.Page, node: node}.SetText(value)
		}
		instance.Current.Texts.set(ref, value)
	}
	for key, old := range instance.Current.Attrs {
		if _, present := instance.Next.Attrs[key]; present || old.Removed {
			continue
		}
		if node := instance.Refs[key.Ref]; node != nil {
			removeHTMLComponentAttribute(world, instance, node, key.Name)
		}
	}
	for key, value := range instance.Next.Attrs {
		if node := instance.Refs[key.Ref]; node != nil {
			if value.Removed {
				removeHTMLComponentAttribute(world, instance, node, key.Name)
			} else if old, present := instance.Current.Attrs[key]; !present || old != value {
				setHTMLComponentAttribute(world, instance, node, key.Name, value.Value)
			}
		}
	}
	for key := range instance.Current.Events {
		if _, present := instance.Next.Events[key]; present {
			continue
		}
		removeHTMLComponentEventBinding(world, instance.Page, instance.EventNodes[key], key, entity)
		delete(instance.EventNodes, key)
		delete(instance.Current.Events, key)
	}
	for key := range instance.Next.Events {
		if _, present := instance.Current.Events[key]; present {
			continue
		}
		instance.EventNodes.set(key, instance.Refs[key.Ref])
		addHTMLComponentEventBinding(world, instance.Page, htmlComponentEventBinding{Component: entity, Ref: key.Ref, Kind: key.Kind}, instance.Refs[key.Ref])
		instance.Current.Events.set(key, struct{}{})
	}
	reconcileHTMLComponentKeyed(world, instance)
	instance.ChildrenPending = len(instance.ComponentChildren) != 0
	instance.Current, instance.Next = instance.Next, instance.Current
	instance.Next.reset()
}

func reconcileHTMLComponentChildrenVNodes(world *ecs.World, parentEntity ecs.Entity, instance *htmlComponentInstance) {
	if world == nil || instance == nil {
		return
	}
	// Mounting or unmounting children can grow or swap-remove the parent's ECS
	// row. Keep the page and map references instead of reading that row again.
	page, refs := instance.Page, instance.Refs
	current, spareValues := instance.Current.ComponentChildren, instance.Next.ComponentChildren
	for slot, list := range instance.ComponentChildren {
		if list == nil {
			continue
		}
		slotNode := refs[slot]
		state := current[slot]
		next := state.Values
		if !state.Active {
			next = nil
		}
		reconcileHTMLComponentChildList(world, parentEntity, page, slot, slotNode, list, next)
		// Keep workspaces only for the currently declared child count. Collapsing
		// a large list releases its payloads instead of retaining a high-water pool.
		values := current[slot].Values
		clear(values[:cap(values)][len(next):])
		spare := spareValues[slot].Values
		if len(next) < cap(spare) {
			clear(spare[:cap(spare)][len(next):])
		}
	}
}

func reconcileHTMLComponentChildList(world *ecs.World, parentEntity, page ecs.Entity, slot string, slotNode *uinode.Node, list *htmlComponentChildList, next []ComponentVNode) {
	if list == nil || slotNode == nil || slotNode.Type != uinode.ElementNode {
		return
	}
	if list.Index.trim(len(next)) {
		list.Items = reuse.Compact(list.Items, 64)
		list.Scratch, list.Nodes, list.roots = nil, nil, nil
	}
	list.Index.reset(max(len(list.Items), len(next)))
	old := list.Items
	for index, item := range old {
		list.Index.values[item.Key] = uint64(index+1) << 2
	}
	items := reuse.Resize(list.Scratch, len(next))[:0]
	for _, vnode := range next {
		entry := list.Index.values[vnode.Key]
		if vnode.definition == nil || vnode.values == nil || entry&htmlComponentKeySeen != 0 {
			continue
		}
		list.Index.values[vnode.Key] = entry | htmlComponentKeySeen
		var item htmlComponentChildItem
		if position := entry >> 2; position != 0 {
			item = old[position-1]
		}
		if item.Entity != 0 && item.Definition != vnode.definition {
			UnmountComponent(world, item.Entity)
			item = htmlComponentChildItem{}
		}
		if item.Entity == 0 || !world.IsAlive(item.Entity) {
			entity, err := vnode.definition.mountChild(world, parentEntity, slot, vnode.Key, vnode.values)
			if err != nil {
				continue
			}
			item = htmlComponentChildItem{Key: vnode.Key, Definition: vnode.definition, Entity: entity}
			renderMountedHTMLComponent(world, entity)
		} else {
			vnode.definition.updateChild(world, item.Entity, vnode.values)
			item.Definition = vnode.definition
			renderDirtyHTMLComponent(world, item.Entity)
		}
		items = append(items, item)
	}
	for _, oldItem := range old {
		if list.Index.values[oldItem.Key]&htmlComponentKeySeen == 0 && oldItem.Entity != 0 && world.IsAlive(oldItem.Entity) {
			UnmountComponent(world, oldItem.Entity)
		}
	}
	changed := len(old) != len(items)
	if !changed {
		for index := range old {
			if old[index].Entity != items[index].Entity {
				changed = true
				break
			}
		}
	}
	if changed {
		reorderHTMLComponentChildRoots(world, page, slotNode, list, items)
	}
	clear(old)
	list.Items, list.Scratch = items, old[:0]
}

func renderMountedHTMLComponent(world *ecs.World, entity ecs.Entity) {
	instance := world.GetMut[htmlComponentInstance](entity)
	if instance == nil || instance.Definition == nil {
		return
	}
	renderHTMLComponent(world, entity, instance)
}

func reorderHTMLComponentChildRoots(world *ecs.World, owner ecs.Entity, slotNode *uinode.Node, list *htmlComponentChildList, items []htmlComponentChildItem) {
	if slotNode == nil || list == nil {
		return
	}
	if list.Nodes == nil {
		list.Nodes = make(map[*uinode.Node]bool, len(items))
	}
	// The old and new roots both need to be filtered from the unmanaged
	// children. Keep the new roots in order so we only fetch each child once.
	for _, item := range list.Items {
		if child := world.GetRef[htmlComponentInstance](item.Entity); child != nil {
			for _, root := range child.Roots {
				if root != nil {
					list.Nodes[root] = true
				}
			}
		}
	}
	roots := list.roots[:0]
	for _, item := range items {
		if child := world.GetRef[htmlComponentInstance](item.Entity); child != nil {
			for _, root := range child.Roots {
				if root != nil {
					list.Nodes[root] = true
					roots = append(roots, root)
					root.Parent = slotNode
				}
			}
		}
	}
	children := slotNode.Children
	remaining := children[:0]
	for _, child := range children {
		if !list.Nodes[child] {
			remaining = append(remaining, child)
		}
	}
	clear(children[len(remaining):])
	clear(list.Nodes)
	slotNode.Children = append(remaining, roots...)
	clear(roots)
	list.roots = roots[:0]
	element.SynchronizeTextContent(slotNode)
	Node{world: world, owner: owner, node: slotNode}.markMutation(htmlMutationStructure)
}

func reconcileHTMLComponentKeyed(world *ecs.World, instance *htmlComponentInstance) {
	for ref, list := range instance.Keyed {
		container := instance.Refs[ref]
		if container == nil || container.Type != uinode.ElementNode || list == nil {
			if list != nil {
				list.resetPending()
			}
			continue
		}
		next := list.Pending.Values
		if !list.Pending.Active {
			next = nil
		}
		reconcileHTMLComponentKeyedList(world, instance.Page, container, list, next, instance.Definition.scopeClass)
		list.resetPending()
	}
}

func reconcileHTMLComponentKeyedList(world *ecs.World, owner ecs.Entity, parent *uinode.Node, list *htmlComponentKeyedList, next []VNode, scopeClass string) {
	if list.trim(len(next)) {
		list.Nodes = make(map[*uinode.Node]bool, len(list.Items))
		for _, item := range list.Items {
			list.Nodes[item.Node] = true
		}
		children := make(map[*uinode.Node]*htmlComponentVNodeChildren, len(list.Children))
		maps.Copy(children, list.Children)
		list.Children = children
		list.Pending.Values = reuse.Compact(list.Pending.Values, 64)
		parent.Children = reuse.Compact(parent.Children, 64)
	}
	if list.Anchor == nil && syncStableVNodes(world, owner, parent, list.Items, next, list.Children, scopeClass) {
		return
	}
	if list.Children == nil {
		list.Children = make(map[*uinode.Node]*htmlComponentVNodeChildren)
	}
	if list.Nodes == nil {
		list.Nodes = make(map[*uinode.Node]bool, len(next))
	}
	// Nodes already contains the managed nodes from the previous commit.
	if list.Anchor == nil {
		for _, child := range parent.Children {
			if !list.Nodes[child] {
				list.Anchor = child
				break
			}
		}
	}
	items, changed := reconcileHTMLComponentVNodeList(world, owner, parent, &list.htmlComponentVNodeChildren, next, list.Children, scopeClass)
	if reconcileHTMLComponentChildren(parent, list, items) {
		changed = true
	}
	old := list.Items
	clear(old)
	list.Items, list.Scratch = items, old[:0]
	if changed {
		element.SynchronizeTextContent(parent)
		Node{world: world, owner: owner, node: parent}.markMutation(htmlMutationStructure)
	}
}

// The committed keys are already unique. Validate all of them and the
// actual DOM order before applying any updates, so a fallback never runs twice.
func syncStableVNodes(world *ecs.World, owner ecs.Entity, parent *uinode.Node, old []htmlComponentKeyedItem, next []VNode, children map[*uinode.Node]*htmlComponentVNodeChildren, scopeClass string) bool {
	if len(old) != len(next) || len(parent.Children) != len(old) {
		return false
	}
	for i, item := range old {
		if item.Key != next[i].Key || item.Node != parent.Children[i] || item.Node.Parent != parent || item.Node.Data != next[i].Tag {
			return false
		}
	}
	for i, item := range old {
		syncHTMLComponentVNodeNode(world, owner, item.Node, next[i], children, scopeClass)
	}
	return true
}

// reconcileHTMLComponentVNodeList shares key matching, node reuse and removal.
func reconcileHTMLComponentVNodeList(world *ecs.World, owner ecs.Entity, parent *uinode.Node, list *htmlComponentVNodeChildren, next []VNode, children map[*uinode.Node]*htmlComponentVNodeChildren, scopeClass string) ([]htmlComponentKeyedItem, bool) {
	list.Index.reset(max(len(list.Items), len(next)))
	for index, item := range list.Items {
		list.Index.values[item.Key] = uint64(index+1) << 2
	}

	items := reuse.Resize(list.Scratch, len(next))[:0]
	for _, vnode := range next {
		tag := strings.ToLower(strings.TrimSpace(vnode.Tag))
		entry := list.Index.values[vnode.Key]
		if tag == "" || entry&htmlComponentKeySeen != 0 {
			continue
		}
		entry |= htmlComponentKeySeen
		var node *uinode.Node
		if position := entry >> 2; position != 0 {
			candidate := list.Items[position-1].Node
			if candidate != nil && candidate.Data == tag {
				node = candidate
				entry |= htmlComponentKeyUsed
			}
		}
		list.Index.values[vnode.Key] = entry
		if node == nil {
			node = uinode.NewElement(tag)
		}
		syncHTMLComponentVNodeNode(world, owner, node, vnode, children, scopeClass)
		items = append(items, htmlComponentKeyedItem{Key: vnode.Key, Node: node})
	}

	changed := len(items) != len(list.Items)
	for index, item := range list.Items {
		if list.Index.values[item.Key]&htmlComponentKeyUsed == 0 {
			if item.Node != nil && item.Node.Parent == parent {
				if list.Removed == nil {
					list.Removed = make(map[*uinode.Node]struct{})
				}
				list.Removed[item.Node] = struct{}{}
				world.GetMut[htmlRenderState](owner).trackDetached(item.Node)
			}
			clearHTMLComponentVNodeChildren(children, item.Node)
			changed = true
			continue
		}
		if index >= len(items) || items[index].Node != item.Node || item.Node.Parent != parent ||
			(len(parent.Children) == len(items) && parent.Children[index] != item.Node) {
			changed = true
		}
	}
	if len(list.Removed) != 0 {
		parent.KeepChildren(func(node *uinode.Node) bool {
			_, removed := list.Removed[node]
			return !removed
		})
		clear(list.Removed)
	}
	return items, changed
}

func syncHTMLComponentVNodeNode(world *ecs.World, owner ecs.Entity, node *uinode.Node, vnode VNode, children map[*uinode.Node]*htmlComponentVNodeChildren, scopeClass string) {
	if node == nil {
		return
	}
	addHTMLComponentScopeClass(node, scopeClass)
	clearHTMLComponentAttributes(world, owner, node, vnode.Attributes, scopeClass)
	for _, attribute := range vnode.Attributes {
		name := strings.ToLower(strings.TrimSpace(attribute.Name))
		if name == "" {
			continue
		}
		setHTMLComponentAttributeWithScope(world, owner, node, name, attribute.Value, scopeClass)
	}
	if htmlComponentVoidTag(node.Data) {
		if len(node.Children) != 0 {
			Node{world: world, owner: owner, node: node}.Clear()
		}
		clearHTMLComponentVNodeChildren(children, node)
		return
	}
	if len(vnode.Children) == 0 {
		clearHTMLComponentVNodeChildren(children, node)
		Node{world: world, owner: owner, node: node}.SetText(vnode.Text)
		return
	}
	if children[node] == nil {
		children[node] = &htmlComponentVNodeChildren{}
	}
	reconcileHTMLComponentVNodeChildren(world, owner, node, children[node], vnode.Children, children, scopeClass)
}

func reconcileHTMLComponentVNodeChildren(world *ecs.World, owner ecs.Entity, parent *uinode.Node, list *htmlComponentVNodeChildren, next []VNode, children map[*uinode.Node]*htmlComponentVNodeChildren, scopeClass string) {
	if parent == nil || list == nil {
		return
	}
	if list.trim(len(next)) {
		parent.Children = reuse.Compact(parent.Children, 64)
	}
	if syncStableVNodes(world, owner, parent, list.Items, next, children, scopeClass) {
		return
	}
	items, changed := reconcileHTMLComponentVNodeList(world, owner, parent, list, next, children, scopeClass)
	if changed || len(parent.Children) != len(items) {
		// Retained keyed nodes already belong to parent. Mark them before
		// replacing the child slice to identify any displaced unmanaged nodes.
		for _, item := range items {
			item.Node.Parent = nil
		}
		state := world.GetMut[htmlRenderState](owner)
		parent.KeepChildren(func(child *uinode.Node) bool {
			if child.Parent == parent {
				state.trackDetached(child)
			}
			return false
		})
		for _, item := range items {
			parent.AppendChild(item.Node)
		}
		element.SynchronizeTextContent(parent)
		Node{world: world, owner: owner, node: parent}.markMutation(htmlMutationStructure)
	}
	old := list.Items
	clear(old)
	list.Items, list.Scratch = items, old[:0]
}

func clearHTMLComponentVNodeChildren(children map[*uinode.Node]*htmlComponentVNodeChildren, node *uinode.Node) {
	if node == nil || len(children) == 0 {
		return
	}
	delete(children, node)
	for _, child := range node.Children {
		clearHTMLComponentVNodeChildren(children, child)
	}
}

func htmlComponentVoidTag(tag string) bool {
	switch strings.ToLower(tag) {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

func clearHTMLComponentAttributes(world *ecs.World, owner ecs.Entity, node *uinode.Node, attributes []VNodeAttribute, scopeClass string) {
	if node == nil || node.AttrCount() == 0 {
		return
	}
	if len(attributes) == 0 {
		for name := range node.Attributes() {
			removeHTMLComponentAttributeWithScope(world, owner, node, name, scopeClass)
		}
		return
	}
	var small [8]string
	if len(attributes) <= len(small) {
		for i, attribute := range attributes {
			small[i] = strings.ToLower(strings.TrimSpace(attribute.Name))
		}
		for name := range node.Attributes() {
			if !slices.Contains(small[:len(attributes)], name) {
				removeHTMLComponentAttributeWithScope(world, owner, node, name, scopeClass)
			}
		}
		return
	}
	names := world.FrameScratchMap[htmlComponentAttributeNamesScratch, string, struct{}]()
	for _, attribute := range attributes {
		names[strings.ToLower(strings.TrimSpace(attribute.Name))] = struct{}{}
	}
	for name := range node.Attributes() {
		if _, found := names[name]; !found {
			removeHTMLComponentAttributeWithScope(world, owner, node, name, scopeClass)
		}
	}
}

func addHTMLComponentScopeClass(node *uinode.Node, scopeClass string) {
	if scopeClass == "" {
		return
	}
	value := node.AttrValue("class")
	if value == "" {
		node.SetAttr("class", scopeClass)
	} else if !css.HasClassToken(value, scopeClass) {
		node.SetAttr("class", value+" "+scopeClass)
	}
}

func prepareHTMLComponentSubtree(node *uinode.Node, scopeClass string, refs map[string]*uinode.Node) {
	// Empty elements share the common scope attribute; edits detach its storage.
	var scopeAttributes uinode.Node
	var visit func(*uinode.Node)
	visit = func(node *uinode.Node) {
		if node == nil {
			return
		}
		if node.Type == uinode.ElementNode && scopeClass != "" {
			if node.AttrCount() == 0 {
				if scopeAttributes.AttrCount() == 0 {
					scopeAttributes.SetAttr("class", scopeClass)
				}
				node.ShareAttributes(&scopeAttributes)
			} else {
				addHTMLComponentScopeClass(node, scopeClass)
			}
		}
		if refs != nil {
			if ref, ok := node.Attr("data-ref"); ok && ref != "" {
				refs[ref] = node
			}
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(node)
}

func setHTMLComponentAttribute(world *ecs.World, instance *htmlComponentInstance, node *uinode.Node, name, value string) {
	if instance == nil {
		return
	}
	scopeClass := ""
	if instance.Definition != nil {
		scopeClass = instance.Definition.scopeClass
	}
	setHTMLComponentAttributeWithScope(world, instance.Page, node, name, value, scopeClass)
}

func setHTMLComponentAttributeWithScope(world *ecs.World, owner ecs.Entity, node *uinode.Node, name, value, scopeClass string) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "class" && scopeClass != "" && !css.HasClassToken(value, scopeClass) {
		if value == "" {
			value = scopeClass
		} else {
			// Reconciliation carries the authored classes, while the DOM also
			// carries the scope. Compare the stored value before allocating it.
			suffix, ok := strings.CutPrefix(node.AttrValue("class"), value)
			if ok && strings.HasPrefix(suffix, " ") && suffix[1:] == scopeClass {
				return
			}
			value += " " + scopeClass
		}
	}
	Node{world: world, owner: owner, node: node}.SetAttribute(name, value)
}

func removeHTMLComponentAttribute(world *ecs.World, instance *htmlComponentInstance, node *uinode.Node, name string) {
	if instance == nil {
		return
	}
	scopeClass := ""
	if instance.Definition != nil {
		scopeClass = instance.Definition.scopeClass
	}
	removeHTMLComponentAttributeWithScope(world, instance.Page, node, name, scopeClass)
}

func removeHTMLComponentAttributeWithScope(world *ecs.World, owner ecs.Entity, node *uinode.Node, name, scopeClass string) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "class" && scopeClass != "" {
		Node{world: world, owner: owner, node: node}.SetAttribute("class", scopeClass)
		return
	}
	Node{world: world, owner: owner, node: node}.RemoveAttribute(name)
}

func reconcileHTMLComponentChildren(parent *uinode.Node, list *htmlComponentKeyedList, items []htmlComponentKeyedItem) bool {
	if parent == nil {
		return false
	}
	children := parent.Children
	remaining := children[:0]
	insertAt := -1
	// Check placement before compacting in place overwrites the old order.
	changed := false
	managed := 0
	for index, child := range children {
		if list.Nodes[child] {
			changed = changed || managed >= len(items) || items[managed].Node != child
			managed++
			continue
		}
		if child == list.Anchor {
			insertAt = len(remaining)
		}
		position := len(remaining)
		if insertAt >= 0 {
			position += len(items)
		}
		changed = changed || index != position
		remaining = append(remaining, child)
	}
	if insertAt < 0 {
		insertAt = len(remaining)
	}
	baseLength := len(remaining)
	needed := baseLength + len(items)
	if cap(remaining) < needed {
		grown := make([]*uinode.Node, baseLength, needed)
		copy(grown, remaining)
		remaining = grown
	}
	remaining = remaining[:needed]
	copy(remaining[insertAt+len(items):], remaining[insertAt:baseLength])
	clear(list.Nodes)
	for index, item := range items {
		remaining[insertAt+index] = item.Node
		list.Nodes[item.Node] = true
		item.Node.Parent = parent
	}
	parent.Children = remaining
	return changed || len(children) != len(remaining)
}

// A page owns one stable builder even when ECS moves its component row.
// Published stylesheets and their prefixes must stay immutable.
type htmlComponentPageCSS struct {
	refs           map[*htmlDefinitionRuntime]int
	base           string
	order          []htmlComponentCSSEntry
	joined         strings.Builder
	componentBytes int // includes one separator per component
}

type htmlComponentCSSEntry struct {
	definition *htmlDefinitionRuntime
	css        string
}

func componentPageCSS(world *ecs.World, page ecs.Entity) *htmlComponentPageCSS {
	if p := world.GetMut[*htmlComponentPageCSS](page); p != nil {
		return *p
	}
	return nil
}

// SetBaseCSS replaces the page stylesheet while preserving mounted component
// styles. Unchanged values reuse the retained stylesheet without allocation.
func SetBaseCSS(world *ecs.World, page ecs.Entity, cssText string) bool {
	surface := world.GetMut[Surface](page)
	if surface == nil {
		return false
	}
	if state := componentPageCSS(world, page); state != nil {
		if state.base == cssText {
			return false
		}
		state.base = cssText
		surface.CSS = state.rebuild()
		return true
	}
	if surface.CSS == cssText {
		return false
	}
	surface.CSS = cssText
	return true
}

func attachHTMLComponentCSS(world *ecs.World, page ecs.Entity, definition *htmlDefinitionRuntime, cssText string) error {
	if cssText == "" {
		return nil
	}
	state := componentPageCSS(world, page)
	if state == nil {
		surface := world.GetRef[Surface](page)
		if surface == nil {
			return errors.New("ecs: HTML page " + strconv.FormatUint(uint64(page), 10) + " is missing")
		}
		state = &htmlComponentPageCSS{base: surface.CSS, refs: make(map[*htmlDefinitionRuntime]int)}
		if err := world.Insert(page, state); err != nil {
			return err
		}
	}
	if count := state.refs[definition]; count > 0 {
		state.refs[definition] = count + 1
		return nil
	}
	surface := world.GetMut[Surface](page)
	if surface == nil {
		return errors.New("ecs: HTML page " + strconv.FormatUint(uint64(page), 10) + " is missing")
	}
	state.refs[definition] = 1
	state.order = append(state.order, htmlComponentCSSEntry{definition, cssText})
	state.componentBytes += len(cssText) + 1
	surface.CSS = state.appendCSS(cssText)
	return nil
}

func detachHTMLComponentCSS(world *ecs.World, page ecs.Entity, definition *htmlDefinitionRuntime) error {
	state := componentPageCSS(world, page)
	if state == nil {
		return nil
	}
	count := state.refs[definition]
	if count == 0 {
		return nil
	}
	if count > 1 {
		state.refs[definition] = count - 1
		return nil
	}
	surface := world.GetMut[Surface](page)
	if surface == nil {
		return errors.New("ecs: HTML page " + strconv.FormatUint(uint64(page), 10) + " is missing")
	}
	delete(state.refs, definition)
	// Unmounts usually follow reverse mount order.
	last := len(state.order) - 1
	index := last
	for state.order[index].definition != definition {
		index--
	}
	state.componentBytes -= len(state.order[index].css) + 1
	state.order = slices.Delete(state.order, index, index+1)
	size := state.length()
	if index == last && size > 0 && state.joined.Cap() <= max(4096, 4*size) {
		surface.CSS = state.joined.String()[:size]
	} else {
		surface.CSS = state.rebuild()
	}
	return nil
}

func (state *htmlComponentPageCSS) length() int {
	if state.base == "" {
		return max(0, state.componentBytes-1)
	}
	return len(state.base) + state.componentBytes
}

func (state *htmlComponentPageCSS) appendCSS(cssText string) string {
	end := state.length()
	start := end - len(cssText)
	if start == 0 {
		return cssText
	}
	b := &state.joined
	if b.Len() == start-1 {
		b.Grow(len(cssText) + 1)
		b.WriteByte('\n')
		b.WriteString(cssText)
		return b.String()
	}
	// A recently unmounted suffix can be published again without a copy.
	if full := b.String(); end <= len(full) && full[start-1] == '\n' && full[start:end] == cssText {
		return full[:end]
	}
	return state.rebuild()
}

func (state *htmlComponentPageCSS) rebuild() string {
	b := &state.joined
	b.Reset()
	if len(state.order) == 0 {
		return state.base
	}
	if state.base == "" && len(state.order) == 1 {
		return state.order[0].css
	}
	b.Grow(state.length())
	b.WriteString(state.base)
	for _, entry := range state.order {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(entry.css)
	}
	return b.String()
}
