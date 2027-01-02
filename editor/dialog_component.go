package editor

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	editorresources "github.com/onix-engine/onix/editor/resources"
	engineui "github.com/onix-engine/onix/ui"
	"github.com/onix-engine/onix/ui/html"
)

type editorDialogComponentProps struct {
	Frame *editorDialogFrame
}
type editorDialogComponentState struct{ styles editorViewStrings }

type editorDialogElement struct {
	Type        string
	Text        string
	Selected    string
	Step        string
	ID          string
	Icon        string
	IconSource  string
	IconRef     string
	LabelRef    string
	Value       string
	Style       string
	Class       string
	Source      string
	Name        string
	AriaLabel   string
	AriaPressed string
	Children    []html.VNode
	Attrs       []html.VNodeAttribute
	RemoveAttrs []string
	CheckedSet  bool
	TextSet     bool
	HiddenSet   bool
	Disabled    bool
	DisabledSet bool
	Checked     bool
	ValueSet    bool
	Hidden      bool
	SelectedSet bool
	ReadOnly    bool
	ReadOnlySet bool
	FollowTail  bool
	Button      bool
	Authored    bool
}

type editorDialogSelect struct {
	ID      string
	Options []html.VNode
	attrs   []html.VNodeAttribute
}

// editorDialogFrame is the retained data model for one dialog render. The UI
// layout code only records values here; HTML component reconciliation owns the
// DOM writes and control lifetime.
type editorDialogFrame struct {
	Elements map[string]*editorDialogElement
	Alert    []html.VNode
	Selects  []editorDialogSelect
	names    []string
	styles   editorViewStrings
	Root     rect
	Panel    rect
}

func (f *editorDialogFrame) reset(root, panel rect) {
	f.Root, f.Panel = root, panel
	f.styles.reset()
	// Authored controls stay in the component tree for the lifetime of the
	// dialog. Mark every previously bound node inactive first, then let the
	// current layout pass re-enable the nodes it uses. Keeping the descriptor
	// means a hidden input retains authored attributes such as type and
	// aria-label instead of being reset to Chromium's default text input.
	for _, element := range f.Elements {
		element.Hidden, element.HiddenSet = true, true
		element.Style = "display:none !important"
	}
	if len(f.Alert) > 0 {
		f.Alert[0].Text = ""
		f.Alert = f.Alert[:0]
	}
	f.Selects = f.Selects[:0]
	clear(f.names)
	f.names = f.names[:0]
}

func (f *editorDialogFrame) element(id string) *editorDialogElement {
	if f.Elements == nil {
		f.Elements = make(map[string]*editorDialogElement)
	}
	if element, ok := f.Elements[id]; ok {
		return element
	}
	element := &editorDialogElement{ID: id}
	f.Elements[id] = element
	return element
}

func (f *editorDialogFrame) selectElement(id string, options []string, selected string) {
	element := f.element(id)
	element.Selected, element.SelectedSet = selected, true
	i := 0
	for i < len(f.Selects) && f.Selects[i].ID != id {
		i++
	}
	if i == len(f.Selects) {
		f.Selects = slices.Grow(f.Selects, 1)[:i+1]
	}
	// Keyed copies the nodes, but their attributes must outlive this render.
	s := &f.Selects[i]
	s.ID = id
	clear(s.Options)
	clear(s.attrs)
	s.Options = slices.Grow(s.Options[:0], len(options))
	s.attrs = slices.Grow(s.attrs[:0], 2*len(options))
	for index, option := range options {
		start := len(s.attrs)
		s.attrs = append(s.attrs, html.VNodeAttribute{Name: "value", Value: option})
		if option == selected {
			s.attrs = append(s.attrs, html.VNodeAttribute{Name: "selected"})
		}
		s.Options = append(s.Options, html.VNode{Key: uint64(index + 1), Tag: "option", Text: option, Attributes: s.attrs[start:len(s.attrs):len(s.attrs)]})
	}
}

func (f *editorDialogFrame) showError(message string, bounds rect) {
	f.Alert = slices.Grow(f.Alert[:0], 1)[:1]
	node := &f.Alert[0]
	node.Key, node.Tag, node.Text = 1, "span", message
	node.Attributes = append(node.Attributes[:0],
		html.VNodeAttribute{Name: "id", Value: "workspace-dialog-error"},
		html.VNodeAttribute{Name: "role", Value: "alert"},
		html.VNodeAttribute{Name: "style", Value: f.styles.rectStyleExtra(bounds, ";color:#f38b9c;overflow:auto;pointer-events:auto")},
	)
}

func (b *editorViewStrings) dialogRoot(view *html.View, root rect) {
	style := b.floatPair("position:absolute;left:0;top:0;width:", root.W, "px;height:", root.H, "px")
	view.Attr("root", "style", style)
	view.Attr("overlay", "style", strings.TrimPrefix(style, "position:absolute;"))
}

func renderEditorDialogComponent(context html.RenderContext[editorDialogComponentProps, editorDialogComponentState], view *html.View) {
	frame := context.Props.Frame
	if frame == nil {
		return
	}
	styles := &context.State.styles
	styles.reset()
	styles.dialogRoot(view, frame.Root)
	view.Attr("panel", "style", styles.rectStyle(relativeRect(frame.Panel, frame.Root)))
	for _, element := range frame.Elements {
		if element.Button && !element.Authored {
			continue
		}
		if element.Style != "" {
			view.Attr(element.ID, "style", element.Style)
		}
		if element.Class != "" {
			view.Attr(element.ID, "class", element.Class)
		}
		if element.Source != "" {
			view.Attr(element.ID, "src", element.Source)
		}
		if element.Name != "" {
			view.Attr(element.ID, "name", element.Name)
		}
		if element.AriaLabel != "" {
			view.Attr(element.ID, "aria-label", element.AriaLabel)
		}
		if element.AriaPressed != "" {
			view.Attr(element.ID, "aria-pressed", element.AriaPressed)
		}
		if element.Type != "" {
			view.Attr(element.ID, "type", element.Type)
		}
		if element.ValueSet {
			view.Attr(element.ID, "value", element.Value)
		}
		if element.Step != "" {
			view.Attr(element.ID, "step", element.Step)
		}
		if element.HiddenSet {
			if element.Hidden {
				view.Attr(element.ID, "hidden", "")
			} else {
				view.RemoveAttr(element.ID, "hidden")
			}
		}
		if element.DisabledSet {
			if element.Disabled {
				view.Attr(element.ID, "disabled", "")
			} else {
				view.RemoveAttr(element.ID, "disabled")
			}
		}
		if element.CheckedSet {
			if element.LabelRef != "" && !element.Hidden {
				view.Event(element.LabelRef, html.EventClick)
			}
			if element.Checked {
				view.Attr(element.ID, "checked", "")
			} else {
				view.RemoveAttr(element.ID, "checked")
			}
		}
		if element.ReadOnlySet {
			if element.ReadOnly {
				view.Attr(element.ID, "readonly", "")
			} else {
				view.RemoveAttr(element.ID, "readonly")
			}
		}
		for _, attr := range element.Attrs {
			view.Attr(element.ID, attr.Name, attr.Value)
		}
		for _, attr := range element.RemoveAttrs {
			view.RemoveAttr(element.ID, attr)
		}
		if element.Button {
			iconRef, labelRef := element.IconRef, element.LabelRef
			// Static icons belong to the template; only dynamic choices override them.
			if element.IconSource != "" {
				view.Attr(iconRef, "src", element.IconSource)
				view.RemoveAttr(iconRef, "style")
			}
			if strings.Contains(element.Class, "icon-only") {
				view.Attr(labelRef, "style", "display:none")
			} else {
				view.RemoveAttr(labelRef, "style")
			}
			if element.TextSet {
				view.Text(labelRef, element.Text)
			}
		} else if element.TextSet {
			view.Text(element.ID, element.Text)
		}
	}
	view.Keyed("content", frame.Alert)
	for _, selectFrame := range frame.Selects {
		view.Keyed(selectFrame.ID, selectFrame.Options)
	}
}

func updateEditorDialogComponent(context *html.ComponentContext[editorDialogComponentProps, editorDialogComponentState]) {
	frame := context.Props.Frame
	if frame == nil {
		return
	}
	component, ok := context.World.Get[html.Component[editorDialogComponentProps, editorDialogComponentState]](context.Component)
	if !ok {
		return
	}
	for entity, access := range context.World.Query[html.Control]().All {
		control := access.Get()

		if control.Owner != component.Page {
			continue
		}
		element := frame.Elements[control.ID]
		if element == nil || element.Hidden {
			continue
		}
		value, set := element.Value, element.ValueSet
		if control.Tag == "textarea" {
			value, set = element.Text, element.TextSet
			if textarea := context.World.GetMut[engineui.Textarea](entity); textarea != nil {
				textarea.FollowTail = element.FollowTail
			}
		}
		if set && html.ControlValue(context.World, entity) != value {
			html.SetControlValue(context.World, entity, value)
		}
		if element.CheckedSet && control.Checked() != element.Checked {
			engineui.SetHTMLControlChecked(context.World, entity, element.Checked)
		}
		if element.SelectedSet && html.ControlValue(context.World, entity) != element.Selected {
			for index, option := range control.Options {
				if option.Value != element.Selected {
					continue
				}
				engineui.SetHTMLControlSelected(context.World, entity, index)
				break
			}
		}
	}
}

type editorDialogDefinitionCache struct {
	err        error
	definition *html.Definition[editorDialogComponentProps, editorDialogComponentState]
	once       sync.Once
}

var editorDialogDefinitions [len(editorDialogNames)]editorDialogDefinitionCache

var editorDialogNames = [...]string{
	"about",
	"build-error",
	"build-success",
	"build",
	"close-confirm",
	"preferences",
	"progress",
	"project-dialog",
	"scene-create",
	"module-create",
	"folder-create",
	"instance-duplicate",
	"project",
	"run-failure",
	"color-picker",
	"nine-slice",
	workspaceImageDialog,
}

func editorDialogDefinition(name string) (*html.Definition[editorDialogComponentProps, editorDialogComponentState], error) {
	for index, dialogName := range editorDialogNames {
		if dialogName != name {
			continue
		}
		cache := &editorDialogDefinitions[index]
		cache.once.Do(func() {
			cache.definition, cache.err = html.DefineScoped[editorDialogComponentProps, editorDialogComponentState](
				html.NewTemplate(editorresources.DialogHTML(name)), editorresources.DialogCSS, html.Behavior[editorDialogComponentProps, editorDialogComponentState]{
					Render: renderEditorDialogComponent,
					Update: updateEditorDialogComponent,
				},
			)
			if cache.err != nil {
				cache.err = fmt.Errorf("define editor dialog %q: %w", name, cache.err)
			}
		})
		return cache.definition, cache.err
	}
	return nil, fmt.Errorf("editor dialog %q is not component-backed", name)
}
