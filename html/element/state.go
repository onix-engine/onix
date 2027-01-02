package element

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/onix-engine/onix/internal/htmlfeatures"
	uinode "github.com/onix-engine/onix/scene/node"
)

const (
	StateChecked = 1 << iota
	StatePlaceholderShown
	StateIndeterminate
	StateDirtyChecked
	StateValueEmpty
	StateDirtyValue
	StateDirtySelected
)

// InitializeDocument sets document order and form state. Visit observes each
// retained node in preorder. Keep can inspect and exclude a child before its
// subtree is initialized. Removed metadata can be consumed by Keep.
func InitializeDocument(root *uinode.Node, visit func(*uinode.Node), keep func(*uinode.Node) bool) {
	var order uint32
	var radios *radioDefaults
	var parentForm *uinode.Node
	if htmlfeatures.Forms && root != nil {
		parentForm = ancestorTag(root, "form")
	}
	initializeElementStates(root, &order, visit, keep, parentForm, &radios)
	if htmlfeatures.Forms && radios != nil {
		radios.finish(root)
	}
}

// PasswordMask shares the common lengths between layout and live controls.
func PasswordMask(value string) string {
	const group = "••••••••••••••••"
	const mask = group + group + group + group
	n := utf8.RuneCountInString(value)
	if n <= len(mask)/len("•") {
		return mask[:n*len("•")]
	}
	return strings.Repeat("•", n)
}

func HasInputType(node *uinode.Node, inputType string) bool {
	if !htmlfeatures.Forms || node == nil || node.Type != uinode.ElementNode || node.Data != "input" {
		return false
	}
	typeValue, ok := node.Attr("type")
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(typeValue), inputType)
}

func IsChoiceInput(node *uinode.Node) bool {
	return HasInputType(node, "checkbox") || HasInputType(node, "radio")
}

func IsButtonInput(node *uinode.Node) bool {
	return HasInputType(node, "button") || HasInputType(node, "submit") || HasInputType(node, "reset")
}

// IsTextControl reports whether the native HTML renderer uses a text field
// for this form control. An unknown input type uses the text state.
func IsTextControl(tag, inputType string) bool {
	switch tag {
	case "textarea":
		return true
	case "input":
		inputType = strings.TrimSpace(inputType)
		for _, kind := range [...]string{"button", "checkbox", "color", "file", "hidden", "image", "radio", "range", "reset", "submit"} {
			if len(inputType) == len(kind) && strings.EqualFold(inputType, kind) {
				return false
			}
		}
		return true
	}
	return false
}

type checkedRadio struct {
	form *uinode.Node
	node *uinode.Node
	name string
}

type radioGroup struct {
	form *uinode.Node
	name string
}

type radioDefaults struct {
	byID    map[string]*uinode.Node
	winners map[radioGroup]*uinode.Node
	checked []checkedRadio
}

var radioDefaultsPool = sync.Pool{New: func() any { return new(radioDefaults) }}

func restoreChecked(node, form *uinode.Node, radios **radioDefaults, reset bool) {
	radio := HasInputType(node, "radio")
	if !radio && !HasInputType(node, "checkbox") {
		return
	}
	if reset {
		node.States.Clear(StateDirtyChecked)
	}
	_, checked := node.Attr("checked")
	node.States.Set(StateChecked, checked)
	if !radio || !checked {
		return
	}
	name := node.AttrValue("name")
	if name == "" {
		return
	}
	if *radios == nil {
		*radios = radioDefaultsPool.Get().(*radioDefaults)
	}
	r := *radios
	if reset {
		r.selectRadio(form, node, name, true)
	} else {
		// Explicit owners may occur later during document initialization.
		r.checked = append(r.checked, checkedRadio{form: form, node: node, name: name})
	}
}

func (r *radioDefaults) finish(root *uinode.Node) {
	if len(r.checked) > 1 {
		r.normalize(root)
	}
	r.release()
}

func (r *radioDefaults) release() {
	if max(cap(r.checked), len(r.byID), len(r.winners)) > 4096 {
		return
	}
	clear(r.checked)
	r.checked = r.checked[:0]
	clear(r.byID)
	clear(r.winners)
	radioDefaultsPool.Put(r)
}

// In tree order the last checked radio wins. Reset clears dirtyness, while
// initial group resolution marks both participants of a conflict dirty.
func (r *radioDefaults) selectRadio(form, node *uinode.Node, name string, reset bool) {
	if r.winners == nil {
		r.winners = make(map[radioGroup]*uinode.Node)
	}
	key := radioGroup{form: form, name: name}
	if previous := r.winners[key]; previous != nil {
		previous.States.Set(StateChecked, false)
		if !reset {
			previous.States.Set(StateDirtyChecked, true)
			node.States.Set(StateDirtyChecked, true)
		}
	}
	r.winners[key] = node
}

func (r *radioDefaults) normalize(root *uinode.Node) {
	indexed := false
	for _, radio := range r.checked {
		owner := radio.form
		if id, explicit := radio.node.Attr("form"); explicit {
			if !indexed {
				if r.byID == nil {
					r.byID = make(map[string]*uinode.Node)
				}
				indexIDs(treeRoot(root), r.byID)
				indexed = true
			}
			owner = indexedForm(r.byID[id])
		}
		r.selectRadio(owner, radio.node, radio.name, false)
	}
}

func indexIDs(node *uinode.Node, byID map[string]*uinode.Node) {
	if node == nil {
		return
	}
	if node.Type == uinode.ElementNode {
		if id, _ := node.Attr("id"); id != "" && byID[id] == nil {
			byID[id] = node
		}
	}
	for _, child := range node.Children {
		indexIDs(child, byID)
	}
}

// UncheckRadioGroup clears the other checked radios and reports affected nodes.
func UncheckRadioGroup(except *uinode.Node, byID map[string]*uinode.Node, changed func(*uinode.Node)) {
	if !HasInputType(except, "radio") {
		return
	}
	name := except.AttrValue("name")
	if name == "" {
		return
	}
	owner := FormOwner(except, byID)
	var walk func(*uinode.Node)
	walk = func(node *uinode.Node) {
		if node == nil {
			return
		}
		if node != except && HasInputType(node, "radio") && node.AttrValue("name") == name && IsChecked(node) && FormOwner(node, byID) == owner {
			node.States.Set(StateChecked, false)
			node.States.Set(StateDirtyChecked, true)
			if changed != nil {
				changed(node)
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(treeRoot(except))
}

func ancestorTag(node *uinode.Node, tag string) *uinode.Node {
	for node = node.Parent; node != nil; node = node.Parent {
		if node.Type == uinode.ElementNode && node.Data == tag {
			return node
		}
	}
	return nil
}

// FormOwner returns the form associated with a form control. An explicit form
// attribute takes precedence over the nearest ancestor form.
// A document index avoids searching the tree for each associated control.
func FormOwner(node *uinode.Node, byID map[string]*uinode.Node) *uinode.Node {
	if node == nil {
		return nil
	}
	if id, explicit := node.Attr("form"); explicit {
		if byID != nil {
			return indexedForm(byID[id])
		}
		return indexedForm(treeRoot(node).FindByID(id))
	}
	return ancestorTag(node, "form")
}

func indexedForm(node *uinode.Node) *uinode.Node {
	if node != nil && node.Type == uinode.ElementNode && node.Data == "form" {
		return node
	}
	return nil
}

func treeRoot(node *uinode.Node) *uinode.Node {
	for node != nil && node.Parent != nil {
		node = node.Parent
	}
	return node
}

// TabIndex parses the global tabindex attribute as a valid signed integer.
func TabIndex(node *uinode.Node) (int, bool) {
	if node == nil || node.Type != uinode.ElementNode {
		return 0, false
	}
	raw, ok := node.Attr("tabindex")
	if !ok {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	return value, err == nil
}

// IsContentEditable resolves the enumerated contenteditable attribute through
// the element's ancestors.
func IsContentEditable(node *uinode.Node) bool {
	for current := node; current != nil; current = current.Parent {
		if current.Type != uinode.ElementNode {
			continue
		}
		raw, ok := current.Attr("contenteditable")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "", "true", "plaintext-only":
			return true
		case "false":
			return false
		}
	}
	return false
}

// IsEditingHost reports whether node starts a contenteditable region. Nested
// editable descendants are not independent sequential focus targets.
func IsEditingHost(node *uinode.Node) bool {
	if node == nil || node.Type != uinode.ElementNode || !IsContentEditable(node) {
		return false
	}
	parent := node.Parent
	for parent != nil && parent.Type != uinode.ElementNode {
		parent = parent.Parent
	}
	return !IsContentEditable(parent)
}

func initializeElementStates(node *uinode.Node, order *uint32, visit func(*uinode.Node), keep func(*uinode.Node) bool, form *uinode.Node, radios **radioDefaults) {
	if node == nil {
		return
	}
	node.Order = *order
	*order++
	if visit != nil {
		visit(node)
	}
	if node.Type == uinode.ElementNode {
		switch {
		case htmlfeatures.Forms && node.Data == "form":
			form = node
		case htmlfeatures.Forms && node.Data == "input":
			restoreChecked(node, form, radios, false)
			value, _ := node.Attr("value")
			SetLiveValue(node, value, false)
		case htmlfeatures.Select && node.Data == "option":
			_, selected := node.Attr("selected")
			node.States.Set(StateChecked, selected)
		}
	}
	if keep == nil {
		for _, child := range node.Children {
			initializeElementStates(child, order, visit, nil, form, radios)
		}
	} else {
		node.KeepChildren(func(child *uinode.Node) bool {
			if !keep(child) {
				return false
			}
			initializeElementStates(child, order, visit, keep, form, radios)
			return true
		})
	}
	if node.Type == uinode.ElementNode {
		switch {
		case htmlfeatures.Select && node.Data == "select":
			resetSelectStates(node)
		case htmlfeatures.TextEditing && node.Data == "textarea":
			setLiveValueEmpty(node, !hasTextContent(node), false)
		}
	}
}

func resetSelectStates(node *uinode.Node) {
	if htmlfeatures.Select {
		defaultSelectOption(node, true, nil)
	}
}

// WalkSelectOptions visits options in tree order. Disabledness here includes
// the optgroup, independent of whether the select itself can receive input.
// Returning false stops the traversal.
func WalkSelectOptions(node *uinode.Node, visit func(*uinode.Node, bool) bool) bool {
	return walkOptions(node, false, visit)
}

func walkOptions(node *uinode.Node, groupDisabled bool, visit func(*uinode.Node, bool) bool) bool {
	if node == nil {
		return true
	}
	for _, child := range node.Children {
		if child == nil || child.Type != uinode.ElementNode {
			continue
		}
		if child.Data == "option" {
			_, disabled := child.Attr("disabled")
			if !visit(child, groupDisabled || disabled) {
				return false
			}
			continue
		}
		disabled := groupDisabled
		if child.Data == "optgroup" {
			_, disabled = child.Attr("disabled")
		}
		if !walkOptions(child, disabled, visit) {
			return false
		}
	}
	return true
}

func selectDisplaySize(node *uinode.Node) int {
	raw, ok := node.Attr("size")
	if !ok {
		return 1
	}
	size, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || size <= 0 {
		return 1
	}
	return size
}

// WalkSelectDefaults visits options with their disabled and authored selected
// flags and returns the effective default index without changing live state.
func WalkSelectDefaults(node *uinode.Node, visit func(option *uinode.Node, disabled, selected bool)) int {
	return defaultSelectOption(node, false, visit)
}

func defaultSelectOption(node *uinode.Node, reset bool, visit func(*uinode.Node, bool, bool)) int {
	_, multiple := node.Attr("multiple")
	var firstEnabled, selected *uinode.Node
	index, firstIndex, selectedIndex := 0, -1, -1
	WalkSelectOptions(node, func(option *uinode.Node, disabled bool) bool {
		_, authored := option.Attr("selected")
		if reset {
			option.States.Set(StateChecked, authored)
			option.States.Clear(StateDirtySelected)
		} else if visit != nil {
			visit(option, disabled, authored)
		}
		if authored && (!multiple || selected == nil) {
			if reset && selected != nil {
				selected.States.Set(StateChecked, false)
			}
			selected, selectedIndex = option, index
		}
		if !multiple && firstEnabled == nil && !disabled {
			firstEnabled, firstIndex = option, index
		}
		index++
		return true
	})
	if selected != nil || multiple || firstEnabled == nil || selectDisplaySize(node) != 1 {
		return selectedIndex
	}
	if reset {
		firstEnabled.States.Set(StateChecked, true)
	}
	return firstIndex
}

// SetSelectedIndex updates live option selectedness. Only the selected option
// gets a dirty flag. Other options retain their previous dirtyness.
func SetSelectedIndex(selectNode *uinode.Node, selected int) {
	index := 0
	WalkSelectOptions(selectNode, func(option *uinode.Node, disabled bool) bool {
		option.States.Set(StateChecked, index == selected)
		if index == selected {
			option.States.Set(StateDirtySelected, true)
		}
		index++
		return true
	})
}

// SetOptionSelected updates one option's selectedness as the selected IDL
// property does. A single-select keeps at most one selected option.
func SetOptionSelected(option *uinode.Node, selected bool) bool {
	if option == nil || option.Type != uinode.ElementNode || option.Data != "option" {
		return false
	}
	option.States.Set(StateDirtySelected, true)
	setOptionSelected(option, selected)
	return true
}

// SynchronizeSelectedAttribute applies an option selected content-attribute
// mutation unless that option's live selectedness is dirty.
func SynchronizeSelectedAttribute(option *uinode.Node, present bool) {
	if !htmlfeatures.Select || option == nil || option.Type != uinode.ElementNode || option.Data != "option" {
		return
	}
	dirty, _ := option.States.Get(StateDirtySelected)
	if dirty {
		return
	}
	setOptionSelected(option, present)
}

func setOptionSelected(option *uinode.Node, selected bool) {
	option.States.Set(StateChecked, selected)
	selectNode := ancestorTag(option, "select")
	if selectNode == nil {
		return
	}
	if _, multiple := selectNode.Attr("multiple"); multiple {
		return
	}
	if selected {
		WalkSelectOptions(selectNode, func(other *uinode.Node, _ bool) bool {
			if other != option {
				other.States.Set(StateChecked, false)
			}
			return true
		})
	} else {
		normalizeSelection(selectNode, preserveSelection)
	}
}

// SynchronizeSelectAttribute applies multiple/size mutations to live
// selectedness using the select element's normalization rules.
func SynchronizeSelectAttribute(selectNode *uinode.Node, name string) {
	if !htmlfeatures.Select || selectNode == nil || selectNode.Type != uinode.ElementNode || selectNode.Data != "select" {
		return
	}
	if _, multiple := selectNode.Attr("multiple"); multiple {
		return
	}
	if name == "multiple" {
		normalizeSelection(selectNode, keepFirst)
		return
	}
	normalizeSelection(selectNode, preserveSelection)
}

// SynchronizeSelectChildren normalizes live selection after an option list
// changes. Keep the last selected option without resetting defaults or dirtyness.
func SynchronizeSelectChildren(node *uinode.Node) {
	if !htmlfeatures.Select {
		return
	}
	for node != nil && (node.Type != uinode.ElementNode || node.Data != "select") {
		node = node.Parent
	}
	if node == nil {
		return
	}
	if _, multiple := node.Attr("multiple"); multiple {
		return
	}
	normalizeSelection(node, keepLast)
}

type selectionPolicy uint8

const (
	preserveSelection selectionPolicy = iota
	keepFirst
	keepLast
)

func normalizeSelection(node *uinode.Node, policy selectionPolicy) {
	fallback := selectDisplaySize(node) == 1
	if !fallback && policy == preserveSelection {
		return
	}
	var first, selected *uinode.Node
	WalkSelectOptions(node, func(option *uinode.Node, disabled bool) bool {
		if first == nil && !disabled {
			first = option
		}
		if !IsChecked(option) {
			return true
		}
		if selected == nil {
			selected = option
		} else if policy == keepFirst {
			option.States.Set(StateChecked, false)
		} else {
			selected.States.Set(StateChecked, false)
			selected = option
		}
		return policy != preserveSelection
	})
	if fallback && selected == nil && first != nil {
		first.States.Set(StateChecked, true)
	}
}

// ResetForm restores controls owned by form to their authored defaults. The
// traversal includes controls associated through an explicit form attribute.
// visit receives each owned control after its default values are restored.
// Radio groups are finalized when the entire traversal completes.
func ResetForm(form *uinode.Node, visit func(*uinode.Node)) bool {
	if form == nil || form.Type != uinode.ElementNode || form.Data != "form" {
		return false
	}
	root := treeRoot(form)
	var radios *radioDefaults
	id := form.AttrValue("id")
	// The first element with this ID must be the form itself.
	if id != "" && root.FindByID(id) != form {
		id = ""
	}
	resetFormControls(root, form, id, false, &radios, visit)
	if radios != nil {
		radios.release()
	}
	return true
}

func resetFormControls(node, form *uinode.Node, id string, inside bool, radios **radioDefaults, visit func(*uinode.Node)) {
	if node == nil {
		return
	}
	if node.Type == uinode.ElementNode {
		switch node.Data {
		case "form":
			inside = node == form
		case "input", "textarea", "select", "button":
			owned := inside
			if target, explicit := node.Attr("form"); explicit {
				owned = id != "" && id == target
			}
			if !owned {
				break
			}
			switch node.Data {
			case "input":
				node.States.Clear(StateDirtyValue)
				SynchronizeValueAttribute(node)
				restoreChecked(node, form, radios, true)
			case "textarea":
				node.States.Clear(StateDirtyValue)
				SynchronizeTextContent(node)
			case "select":
				resetSelectStates(node)
			}
			if visit != nil {
				visit(node)
			}
		}
	}
	for _, child := range node.Children {
		resetFormControls(child, form, id, inside, radios, visit)
	}
}

func IsChecked(node *uinode.Node) bool {
	if node == nil || node.Type != uinode.ElementNode {
		return false
	}
	switch node.Data {
	case "input":
		if !IsChoiceInput(node) {
			return false
		}
	case "option":
	default:
		return false
	}
	checked, resolved := node.States.Get(StateChecked)
	if resolved {
		return checked
	}
	attribute := "checked"
	if node.Data == "option" {
		attribute = "selected"
	}
	_, checked = node.Attr(attribute)
	return checked
}

// SynchronizeCheckedAttribute applies a checked content-attribute mutation to
// live checkedness while the control's dirty checkedness flag is clear.
func SynchronizeCheckedAttribute(node *uinode.Node, present bool) {
	if !IsChoiceInput(node) {
		return
	}
	dirty, _ := node.States.Get(StateDirtyChecked)
	if dirty {
		return
	}
	if present {
		UncheckRadioGroup(node, nil, nil)
	}
	node.States.Set(StateChecked, present)
}

// IsWidgetControl identifies elements rendered by the native HTML widget path.
func IsWidgetControl(node *uinode.Node) bool {
	if node == nil || node.Type != uinode.ElementNode {
		return false
	}
	switch node.Data {
	case "button", "input", "select", "textarea":
		return true
	default:
		return false
	}
}

func SupportsDisabled(node *uinode.Node) bool {
	if node == nil || node.Type != uinode.ElementNode {
		return false
	}
	switch node.Data {
	case "button", "fieldset", "input", "optgroup", "option", "select", "textarea":
		return true
	default:
		return false
	}
}

func IsDisabled(node *uinode.Node) bool {
	if !SupportsDisabled(node) {
		return false
	}
	if _, disabled := node.Attr("disabled"); disabled {
		return true
	}
	if node.Data == "option" {
		for ancestor := node.Parent; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor.Type == uinode.ElementNode && ancestor.Data == "optgroup" {
				if _, disabled := ancestor.Attr("disabled"); disabled {
					return true
				}
			}
			if ancestor.Type == uinode.ElementNode && ancestor.Data == "select" {
				return IsDisabled(ancestor)
			}
		}
	}
	for fieldset := node.Parent; fieldset != nil; fieldset = fieldset.Parent {
		if fieldset.Type != uinode.ElementNode || fieldset.Data != "fieldset" {
			continue
		}
		if _, disabled := fieldset.Attr("disabled"); !disabled {
			continue
		}
		if !withinFirstLegend(node, fieldset) {
			return true
		}
	}
	return false
}

func withinFirstLegend(node, fieldset *uinode.Node) bool {
	var legend *uinode.Node
	for _, child := range fieldset.Children {
		if child != nil && child.Type == uinode.ElementNode && child.Data == "legend" {
			legend = child
			break
		}
	}
	if legend == nil {
		return false
	}
	return node.Within(legend)
}

func SupportsPlaceholder(node *uinode.Node) bool {
	if node == nil || node.Type != uinode.ElementNode {
		return false
	}
	if node.Data == "textarea" {
		return true
	}
	if node.Data != "input" {
		return false
	}
	typeValue, _ := node.Attr("type")
	switch strings.ToLower(strings.TrimSpace(typeValue)) {
	case "", "email", "password", "search", "tel", "text", "url":
		return true
	default:
		return false
	}
}

// SetLiveValue updates the compact value state used by :placeholder-shown.
// The string itself remains owned by the generated form control.
func SetLiveValue(node *uinode.Node, value string, dirty bool) {
	setLiveValueEmpty(node, value == "", dirty)
}

func setLiveValueEmpty(node *uinode.Node, empty, dirty bool) {
	if node == nil || node.Type != uinode.ElementNode || node.Data != "input" && node.Data != "textarea" {
		return
	}
	node.States.Set(StateValueEmpty, empty)
	if dirty {
		node.States.Set(StateDirtyValue, true)
	}
	SynchronizePlaceholderAttribute(node)
}

// SynchronizeValueAttribute updates live value state from an input value
// content attribute while the dirty value flag is clear.
func SynchronizeValueAttribute(node *uinode.Node) {
	if node == nil || node.Type != uinode.ElementNode || node.Data != "input" {
		return
	}
	dirty, _ := node.States.Get(StateDirtyValue)
	if dirty {
		return
	}
	value, _ := node.Attr("value")
	setLiveValueEmpty(node, value == "", false)
}

// SynchronizeTextContent updates a textarea's live value state from its child
// text while the dirty value flag is clear.
func SynchronizeTextContent(node *uinode.Node) {
	if node == nil || node.Type != uinode.ElementNode || node.Data != "textarea" {
		return
	}
	dirty, _ := node.States.Get(StateDirtyValue)
	if dirty {
		return
	}
	setLiveValueEmpty(node, !hasTextContent(node), false)
}

// SynchronizePlaceholderAttribute refreshes :placeholder-shown using the live
// value when available and the authored value otherwise.
func SynchronizePlaceholderAttribute(node *uinode.Node) {
	if !SupportsPlaceholder(node) {
		node.States.Set(StatePlaceholderShown, false)
		return
	}
	empty, resolved := node.States.Get(StateValueEmpty)
	if !resolved {
		if node.Data == "textarea" {
			empty = !hasTextContent(node)
		} else {
			value, _ := node.Attr("value")
			empty = value == ""
		}
	}
	_, hasPlaceholder := node.Attr("placeholder")
	node.States.Set(StatePlaceholderShown, hasPlaceholder && empty)
}

func IsPlaceholderShown(node *uinode.Node) bool {
	if !SupportsPlaceholder(node) {
		return false
	}
	shown, resolved := node.States.Get(StatePlaceholderShown)
	if resolved {
		return shown
	}
	_, hasPlaceholder := node.Attr("placeholder")
	if !hasPlaceholder {
		return false
	}
	if node.Data == "textarea" {
		return !hasTextContent(node)
	}
	value, _ := node.Attr("value")
	return value == ""
}

func hasTextContent(node *uinode.Node) bool {
	if node == nil {
		return false
	}
	if node.Type == uinode.TextNode {
		return node.Data != ""
	}
	for _, child := range node.Children {
		if hasTextContent(child) {
			return true
		}
	}
	return false
}
