package parse

import (
	"strconv"
	"strings"
	"testing"

	"github.com/onix-engine/onix/html/element"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestElementStatesMatchHTMLFormSemantics(t *testing.T) {
	doc, err := Parse(`<div id="plain" disabled></div><fieldset disabled><legend><input id="legend"></legend><input id="field"></fieldset><select><optgroup disabled><option id="option">One</option></optgroup></select><select disabled><option id="select-option">Two</option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	plain := doc.FindByID("plain")
	legend := doc.FindByID("legend")
	field := doc.FindByID("field")
	option := doc.FindByID("option")
	selectOption := doc.FindByID("select-option")
	if element.IsDisabled(plain) {
		t.Fatal("a div with a disabled attribute matched :disabled")
	}
	if element.IsDisabled(legend) {
		t.Fatal("a control in the first legend inherited fieldset disabledness")
	}
	if !element.IsDisabled(field) {
		t.Fatal("a fieldset descendant did not inherit disabledness")
	}
	if !element.IsDisabled(option) {
		t.Fatal("an option did not inherit optgroup disabledness")
	}
	if !element.IsDisabled(selectOption) {
		t.Fatal("an option did not inherit select disabledness")
	}
}

func TestElementStatesSeparateLiveAndAuthoredCheckedness(t *testing.T) {
	doc, err := Parse(`<input id="check" type="checkbox" checked>`)
	if err != nil {
		t.Fatal(err)
	}
	check := doc.FindByID("check")
	check.States.Set(element.StateChecked, false)
	if element.IsChecked(check) {
		t.Fatal("live uncheckedness did not override the checked attribute")
	}
	if _, authored := check.Attr("checked"); !authored {
		t.Fatal("changing live checkedness removed the authored attribute")
	}
	check.RemoveAttr("checked")
	check.States.Set(element.StateChecked, true)
	if !element.IsChecked(check) {
		t.Fatal("live checkedness required a checked attribute")
	}
}

func TestElementStatesUseLastSelectedOptionAndCheckedPseudoState(t *testing.T) {
	doc, err := Parse(`<select><option id="first" selected>First</option><option id="last" selected>Last</option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	first := doc.FindByID("first")
	last := doc.FindByID("last")
	if element.IsChecked(first) || !element.IsChecked(last) {
		t.Fatalf("option checkedness = first:%v last:%v", element.IsChecked(first), element.IsChecked(last))
	}
	if _, ok := first.Attr("selected"); !ok {
		t.Fatal("selection normalization changed the authored selected attribute")
	}
}

func TestEmptyPlaceholderStillProducesPlaceholderShownState(t *testing.T) {
	doc, err := Parse(`<input id="empty" placeholder=""><input id="spaces" placeholder="   ">`)
	if err != nil {
		t.Fatal(err)
	}
	if !element.IsPlaceholderShown(doc.FindByID("empty")) || !element.IsPlaceholderShown(doc.FindByID("spaces")) {
		t.Fatal("empty or whitespace placeholder did not match :placeholder-shown")
	}
}

func TestSelectInitializationMatchesChromium(t *testing.T) {
	doc, err := Parse(`<select id="disabled-first"><option disabled>A</option><option>B</option></select><select id="disabled-select" disabled><option>A</option><option>B</option></select><select id="list" size="2"><option>A</option><option>B</option></select><select id="multiple" multiple><option>A</option><option>B</option></select><select id="authored"><option selected>A</option><option selected>B</option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id   string
		want int
	}{
		{id: "disabled-first", want: 1},
		{id: "disabled-select", want: 0},
		{id: "list", want: -1},
		{id: "multiple", want: -1},
		{id: "authored", want: 1},
	}
	for _, test := range tests {
		if got := selectedIndex(doc.FindByID(test.id)); got != test.want {
			t.Errorf("%s selected index = %d, want %d", test.id, got, test.want)
		}
	}
}

func TestSelectedAttributeUsesPerOptionDirtyness(t *testing.T) {
	doc, err := Parse(`<select id="mode"><option id="first">A</option><option id="second">B</option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	selectNode := doc.FindByID("mode")
	first := doc.FindByID("first")
	second := doc.FindByID("second")
	element.SetSelectedIndex(selectNode, 1)

	first.SetAttr("selected", "")
	element.SynchronizeSelectedAttribute(first, true)
	if got := selectedIndex(selectNode); got != 0 {
		t.Fatalf("non-dirty option selected attribute produced index %d, want 0", got)
	}

	second.SetAttr("selected", "")
	element.SynchronizeSelectedAttribute(second, true)
	if got := selectedIndex(selectNode); got != 0 {
		t.Fatalf("dirty option selected attribute changed live index to %d", got)
	}
	if got := element.WalkSelectDefaults(selectNode, nil); got != 1 {
		t.Fatalf("authored default selected index = %d, want 1", got)
	}
}

func TestMultipleSelectTracksIndependentSelectedOptions(t *testing.T) {
	doc, err := Parse(`<select id="mode" multiple><option id="first" selected>A</option><option id="second">B</option><option id="third" selected>C</option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	mode := doc.FindByID("mode")
	first := doc.FindByID("first")
	second := doc.FindByID("second")
	third := doc.FindByID("third")
	if !element.IsChecked(first) || element.IsChecked(second) || !element.IsChecked(third) || selectedIndex(mode) != 0 {
		t.Fatalf("initial multiple selection = first:%v second:%v third:%v index:%d", element.IsChecked(first), element.IsChecked(second), element.IsChecked(third), selectedIndex(mode))
	}
	if !element.SetOptionSelected(second, true) || !element.SetOptionSelected(third, false) {
		t.Fatal("failed to update multiple selectedness")
	}
	if !element.IsChecked(first) || !element.IsChecked(second) || element.IsChecked(third) || selectedIndex(mode) != 0 {
		t.Fatalf("live multiple selection = first:%v second:%v third:%v index:%d", element.IsChecked(first), element.IsChecked(second), element.IsChecked(third), selectedIndex(mode))
	}
}

func TestSelectMultipleAndSizeAttributeNormalization(t *testing.T) {
	doc, err := Parse(`<select id="multiple" multiple><option id="a" selected>A</option><option id="b" selected>B</option><option id="c" selected>C</option></select><select id="list" size="2"><option id="first">A</option><option>B</option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	multiple := doc.FindByID("multiple")
	multiple.RemoveAttr("multiple")
	element.SynchronizeSelectAttribute(multiple, "multiple")
	if !element.IsChecked(doc.FindByID("a")) || element.IsChecked(doc.FindByID("b")) || element.IsChecked(doc.FindByID("c")) {
		t.Fatal("removing multiple did not retain only the first selection")
	}
	list := doc.FindByID("list")
	if selectedIndex(list) != -1 {
		t.Fatalf("initial list selection = %d, want -1", selectedIndex(list))
	}
	list.RemoveAttr("size")
	element.SynchronizeSelectAttribute(list, "size")
	if selectedIndex(list) != 0 {
		t.Fatalf("default-size selection = %d, want 0", selectedIndex(list))
	}
}

func TestSelectChildChangesNormalizeLiveSelection(t *testing.T) {
	for _, test := range []struct {
		name, attributes string
		multiple         bool
		fallback         int
	}{
		{name: "dropdown", fallback: 1},
		{name: "listbox", attributes: `size="2"`, fallback: -1},
		{name: "multiple", attributes: "multiple", multiple: true, fallback: -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc, err := Parse(`<select id="mode" ` + test.attributes + `><option disabled>A</option><option>B</option></select>`)
			if err != nil {
				t.Fatal(err)
			}
			mode := doc.FindByID("mode")
			element.SetSelectedIndex(mode, 1)
			previous := mode.Children[1]
			group := uinode.NewElement("optgroup")
			option := uinode.NewElement("option", uinode.Attribute{Name: "selected", Value: ""}, uinode.Attribute{Name: "disabled", Value: ""})
			group.AppendChild(option)
			mode.AppendChild(group)
			element.SynchronizeSelectChildren(group)
			if !element.IsChecked(option) || element.IsChecked(previous) != test.multiple {
				t.Fatal("inserted selected option did not normalize existing selection")
			}
			if dirty, _ := previous.States.Get(element.StateDirtySelected); !dirty {
				t.Fatal("structural change cleared existing dirtyness")
			}
			if dirty, _ := option.States.Get(element.StateDirtySelected); dirty {
				t.Fatal("structural change dirtied the inserted option")
			}
			element.SetSelectedIndex(mode, 2)
			mode.Children = mode.Children[:2]
			group.Parent = nil
			element.SynchronizeSelectChildren(mode)
			if got := selectedIndex(mode); got != test.fallback {
				t.Fatalf("selection after removal = %d, want %d", got, test.fallback)
			}
			if allocations := testing.AllocsPerRun(100, func() { element.SynchronizeSelectChildren(mode) }); allocations != 0 {
				t.Fatalf("selection normalization allocated %g times", allocations)
			}
		})
	}
}

func TestResetFormRestoresDefaultsAndClearsDirtyState(t *testing.T) {
	doc, err := Parse(`<form id="settings"><input id="field" value="default" placeholder=""><input id="check" type="checkbox" checked><textarea id="notes">initial</textarea><select id="mode" multiple><option id="first" selected>A</option><option id="second">B</option></select></form><input id="external" form="settings" value="outside">`)
	if err != nil {
		t.Fatal(err)
	}
	form := doc.FindByID("settings")
	field := doc.FindByID("field")
	check := doc.FindByID("check")
	notes := doc.FindByID("notes")
	mode := doc.FindByID("mode")
	first := doc.FindByID("first")
	second := doc.FindByID("second")
	external := doc.FindByID("external")
	element.SetLiveValue(field, "", true)
	element.SetLiveValue(notes, "edited", true)
	element.SetLiveValue(external, "changed", true)
	check.States.Set(element.StateChecked, false)
	check.States.Set(element.StateDirtyChecked, true)
	element.SetOptionSelected(first, false)
	element.SetOptionSelected(second, true)

	if !element.ResetForm(form, nil) {
		t.Fatal("form reset failed")
	}
	if element.IsPlaceholderShown(field) || !element.IsChecked(check) || !element.IsChecked(first) || element.IsChecked(second) {
		t.Fatalf("reset state = placeholder:%v check:%v first:%v second:%v", element.IsPlaceholderShown(field), element.IsChecked(check), element.IsChecked(first), element.IsChecked(second))
	}
	for _, node := range []*uinode.Node{field, notes, external} {
		if dirty, _ := node.States.Get(element.StateDirtyValue); dirty {
			t.Fatalf("dirty value remained on %s", node.Data)
		}
	}
	if dirty, _ := check.States.Get(element.StateDirtyChecked); dirty {
		t.Fatal("dirty checkedness remained after reset")
	}
	if hasDirtySelectedOption(mode) {
		t.Fatal("dirty selectedness remained after reset")
	}

	allocations := testing.AllocsPerRun(100, func() {
		if !element.ResetForm(form, nil) {
			panic("form reset failed")
		}
	})
	if allocations != 0 {
		t.Fatalf("form reset allocated %.0f objects, want 0", allocations)
	}
}

func TestDirtyValueKeepsLivePlaceholderState(t *testing.T) {
	doc, err := Parse(`<input id="field" value="default" placeholder="">`)
	if err != nil {
		t.Fatal(err)
	}
	field := doc.FindByID("field")
	element.SetLiveValue(field, "", true)
	field.SetAttr("value", "new default")
	element.SynchronizeValueAttribute(field)
	if !element.IsPlaceholderShown(field) {
		t.Fatal("dirty empty value was replaced by a non-empty value attribute")
	}
	field.RemoveAttr("placeholder")
	element.SynchronizePlaceholderAttribute(field)
	if element.IsPlaceholderShown(field) {
		t.Fatal("removed placeholder attribute still matched :placeholder-shown")
	}
}

func TestRadioGroupUsesExplicitFormOwnerAndDirtyCheckedness(t *testing.T) {
	doc, err := Parse(`<form id="right"></form><input id="first" type="radio" name="group" form="left" checked><input id="second" type="radio" name="group" form="left" checked><input id="other" type="radio" name="group" form="right" checked><form id="left"></form>`)
	if err != nil {
		t.Fatal(err)
	}
	first := doc.FindByID("first")
	second := doc.FindByID("second")
	other := doc.FindByID("other")
	if element.IsChecked(first) || !element.IsChecked(second) || !element.IsChecked(other) {
		t.Fatalf("radio states = first:%v second:%v other:%v", element.IsChecked(first), element.IsChecked(second), element.IsChecked(other))
	}
	dirty, _ := first.States.Get(element.StateDirtyChecked)
	if !dirty {
		t.Fatal("radio unchecked by group normalization was not marked dirty")
	}
	if dirty, _ := second.States.Get(element.StateDirtyChecked); !dirty {
		t.Fatal("last checked radio lost its dirty checkedness")
	}
	if dirty, _ := other.States.Get(element.StateDirtyChecked); dirty {
		t.Fatal("single checked radio was marked dirty")
	}
	first.RemoveAttr("checked")
	element.SynchronizeCheckedAttribute(first, false)
	first.SetAttr("checked", "")
	element.SynchronizeCheckedAttribute(first, true)
	if element.IsChecked(first) {
		t.Fatal("checked attribute replaced dirty radio checkedness")
	}
}

func TestTabIndexAndContentEditableFocusability(t *testing.T) {
	doc, err := Parse(`<div id="plain"></div><div id="negative" tabindex="-1"></div><div id="invalid" tabindex="nope"></div><div id="editable" contenteditable><span id="nested" contenteditable>Nested</span><span id="blocked" contenteditable="false">Blocked</span></div>`)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := element.TabIndex(doc.FindByID("plain")); ok {
		t.Fatal("missing tabindex parsed as explicit")
	}
	if index, ok := element.TabIndex(doc.FindByID("negative")); !ok || index != -1 {
		t.Fatalf("negative tabindex = %d, %v", index, ok)
	}
	if _, ok := element.TabIndex(doc.FindByID("invalid")); ok {
		t.Fatal("invalid tabindex became focusable")
	}
	editable := doc.FindByID("editable")
	nested := doc.FindByID("nested")
	blocked := doc.FindByID("blocked")
	if !element.IsEditingHost(editable) || element.IsEditingHost(nested) || element.IsContentEditable(blocked) {
		t.Fatalf("editable states = host:%v nested-host:%v blocked:%v", element.IsEditingHost(editable), element.IsEditingHost(nested), element.IsContentEditable(blocked))
	}
}

func TestResetRadioGroupsByOwnerInTreeOrder(t *testing.T) {
	doc, err := Parse(`<input type=radio form=a id=early name=g checked><form id=a><input type=radio name=g checked id=inside><input type=radio id=anonymous checked><input type=radio id=other form=b name=g checked></form><form id=b></form><input type=radio id=last form=a name=g checked>`)
	if err != nil {
		t.Fatal(err)
	}
	form := doc.FindByID("a")
	for _, id := range []string{"early", "inside", "anonymous", "other", "last"} {
		n := doc.FindByID(id)
		n.States.Set(element.StateChecked, id == "inside")
		n.States.Set(element.StateDirtyChecked, true)
	}
	if allocs := testing.AllocsPerRun(50, func() { element.ResetForm(form, nil) }); allocs != 0 {
		t.Fatalf("warm reset allocated %g", allocs)
	}
	for _, id := range []string{"early", "inside", "anonymous", "other", "last"} {
		n := doc.FindByID(id)
		dirty, _ := n.States.Get(element.StateDirtyChecked)
		if element.IsChecked(n) != (id == "anonymous" || id == "last") || dirty != (id == "other") {
			t.Errorf("%s checked=%v dirty=%v", id, element.IsChecked(n), dirty)
		}
	}
}

func BenchmarkResetFormRadioGroups(b *testing.B) {
	for _, count := range []int{128, 256, 512, 1024} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			var source strings.Builder
			source.WriteString("<form>")
			for i := range count {
				source.WriteString("<input type=radio checked name=g")
				source.WriteString(strconv.Itoa(i))
				source.WriteByte('>')
			}
			source.WriteString("</form>")
			doc, err := Parse(source.String())
			if err != nil {
				b.Fatal(err)
			}
			form := doc.Children[0]
			b.ReportAllocs()
			for b.Loop() {
				element.ResetForm(form, nil)
			}
		})
	}
}

func hasDirtySelectedOption(node *uinode.Node) bool {
	return !element.WalkSelectOptions(node, func(option *uinode.Node, _ bool) bool {
		dirty, _ := option.States.Get(element.StateDirtySelected)
		return !dirty
	})
}

func selectedIndex(selectNode *uinode.Node) int {
	index := 0
	if element.WalkSelectOptions(selectNode, func(option *uinode.Node, disabled bool) bool {
		if element.IsChecked(option) {
			return false
		}
		index++
		return true
	}) {
		return -1
	}
	return index
}
