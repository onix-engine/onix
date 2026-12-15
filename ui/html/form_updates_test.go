package html

import (
	"strconv"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/html/parse"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/scene"
)

func TestCheckedStateInvalidatesSiblingStyles(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<style>label{color:blue} input:checked + label{color:red} input:checked ~ .other{color:green}</style><div><input id="box" type="checkbox"><label id="next">A</label><label id="last" class="other">B</label></div>`)
	entity, ok := ControlByID(world, owner, "box")
	if !ok {
		t.Fatal("missing checkbox")
	}
	for _, checked := range []bool{true, false} {
		if !SetControlChecked(world, entity, checked) {
			t.Fatal("toggle failed")
		}
		checkControlSiblingColors(t, world, owner, "next", "last")
	}
}

func checkControlSiblingColors(t *testing.T, world *ecs.World, owner ecs.Entity, ids ...string) {
	t.Helper()
	incrementalSync(t, world)
	state := world.GetRef[htmlRenderState](owner)
	fresh, err := style.ComputeFresh(state.Root, state.Stylesheet, state.Viewport, &state.Input, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		n := incrementalHTMLNode(t, world, owner, id).node
		if got, want := state.Styles[n].Color, fresh[n].Color; got != want {
			t.Errorf("label %s color=%v want %v", id, got, want)
		}
	}
}

func TestRadioAndPlaceholderInvalidateSiblingStyles(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<style>label{color:blue} input:checked + label, input:placeholder-shown + label{color:red}</style>
		<div><input type=radio name=x id=a checked><label id=first>A</label>
		<div><input type=radio name=x id=b><label id=second>B</label></div></div>
		<div><input id=text placeholder=hint><label id=hint>Hint</label></div>`)
	for _, id := range []string{"b", "a"} {
		radio, ok := ControlByID(world, owner, id)
		if !ok || !SetControlChecked(world, radio, true) {
			t.Fatalf("cannot select radio %s", id)
		}
		checkControlSiblingColors(t, world, owner, "first", "second")
	}
	field, ok := ControlByID(world, owner, "text")
	for _, value := range []string{"hello", ""} {
		if !ok || !SetControlValue(world, field, value) {
			t.Fatal("cannot edit text")
		}
		checkControlSiblingColors(t, world, owner, "hint")
	}
}

func TestResetFormRestoresCheckboxMarkWithoutStyleChanges(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<input id=box type=checkbox form=f checked><form id=f></form>`)
	box := incrementalHTMLNode(t, world, owner, "box")
	mark := htmlCullRole(world, owner, box, htmlRoleCheckbox)
	control, ok := ControlByID(world, owner, "box")
	if !ok || mark == 0 || !scene.IsVisible(world, mark) {
		t.Fatal("missing initial checkmark")
	}
	if !SetControlChecked(world, control, false) || scene.IsVisible(world, mark) {
		t.Fatal("checkmark still visible after clearing")
	}
	if !ResetForm(world, owner, "f") || !scene.IsVisible(world, mark) {
		t.Fatal("reset did not restore checkmark")
	}
}

func TestResetFormUpdatesOnlyOwnedControls(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<input id=external value=one form=f><form id=f><input id=inside value=two><input id=other value=three form=g></form><form id=g></form>`)
	for _, id := range []string{"external", "inside", "other"} {
		e, ok := ControlByID(world, owner, id)
		if !ok || !SetControlValue(world, e, "edited") {
			t.Fatalf("failed to edit %s", id)
		}
	}
	if !ResetForm(world, owner, "f") {
		t.Fatal("reset failed")
	}
	for id, want := range map[string]string{"external": "one", "inside": "two", "other": "edited"} {
		e, _ := ControlByID(world, owner, id)
		if got := ControlValue(world, e); got != want {
			t.Errorf("%s value=%q want %q", id, got, want)
		}
	}
}

func BenchmarkExternalFormReset(b *testing.B) {
	for _, count := range []int{128, 512, 1024} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			world, owner := incrementalHTMLFixture(b, strings.Repeat("<input type=checkbox form=f>", count)+"<form id=f></form>")
			got := 0
			for range world.Query[Control]().All {
				got++
			}
			if got != count {
				b.Fatalf("rendered %d controls, want %d", got, count)
			}
			b.ReportAllocs()
			for b.Loop() {
				if !ResetForm(world, owner, "f") {
					b.Fatal("reset failed")
				}
			}
		})
	}
}

func TestSelectionRangePreservesDisabledOptionsAndSummary(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<select id="mode" multiple><option selected>A</option><option>B</option><option disabled selected>C</option><optgroup disabled><option selected>D</option></optgroup><option>E</option></select>`)
	entity, ok := ControlByID(world, owner, "mode")
	if !ok || !SetControlSelectionRange(world, entity, 4, 1) {
		t.Fatal("range selection failed")
	}
	for _, want := range [][2]int{{4, 1}, {1, 4}} {
		if !SetControlSelectionRange(world, entity, want[0], want[1]) {
			t.Fatal("range update failed")
		}
		c := world.GetRef[Control](entity)
		if c.Selected != 1 || c.SelectedCount != 4 || !c.DirtySelected || c.SelectionAnchor != want[0] || c.SelectionFocus != want[1] || len(c.Options) != 5 {
			t.Fatalf("range summary = %+v", c)
		}
		for i, option := range c.Options {
			if option.Selected() != (i != 0) || option.dirtySelected() != (i == 0 || i == 1 || i == 4) {
				t.Errorf("option %d selected=%t dirty=%t", i, option.Selected(), option.dirtySelected())
			}
		}
	}
	if SetControlSelectionRange(world, entity, 0, 5) {
		t.Fatal("accepted out-of-bounds range")
	}
}

func TestSelectionRangeUsesPendingOptionChanges(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<select id=s multiple><option id=a>A</option><optgroup id=g><option id=b>B</option></optgroup><option>C</option></select>`)
	entity, ok := ControlByID(world, owner, "s")
	if !ok {
		t.Fatal("missing select")
	}
	a := incrementalHTMLNode(t, world, owner, "a")
	group := incrementalHTMLNode(t, world, owner, "g")
	if !a.SetAttribute("disabled", "") || !group.SetAttribute("disabled", "") || !SetControlSelectionRange(world, entity, 0, 2) {
		t.Fatal("failed to select across disabled options")
	}
	control := world.GetRef[Control](entity)
	if control.Selected != 2 || control.SelectedCount != 1 || !control.Options[0].Disabled || !control.Options[1].Disabled {
		t.Fatalf("stale disabled flags before sync: %+v", control.Options)
	}
	if !group.RemoveAttribute("disabled") || !a.Remove() || !SetControlSelectionRange(world, entity, 0, 0) {
		t.Fatal("failed to select reordered options")
	}
	control = world.GetRef[Control](entity)
	if len(control.Options) != 2 || control.Options[0].Label != "B" || !control.Options[0].Selected() || control.Options[1].Selected() {
		t.Fatalf("stale options after removal: %+v", control.Options)
	}
	if SetControlSelectionRange(world, entity, 0, 2) {
		t.Fatal("accepted an index past the end of the live list")
	}
	if !incrementalHTMLNode(t, world, owner, "s").RemoveAttribute("multiple") || SetControlSelectionRange(world, entity, 0, 1) {
		t.Fatal("accepted a range after removing multiple")
	}
}

func TestExternalFormFollowsFirstIDAndPendingRename(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id=f></div><input id=external form=f><form id=f></form>`)
	control, ok := ControlByID(world, owner, "external")
	if !ok || HasControlForm(world, control) || world.GetRef[Control](control).FormID != "" {
		t.Fatal("a later form with a duplicate ID claimed the input")
	}
	first := incrementalHTMLNode(t, world, owner, "f")
	if !first.SetAttribute("id", "other") || !HasControlForm(world, control) || !HasForm(world, owner, "f") {
		t.Fatal("pending ID mutation did not expose the form")
	}
	if !SetControlValue(world, control, "edit") || !ResetControlForm(world, control) || ControlValue(world, control) != "" {
		t.Fatal("external reset missed the new owner")
	}
	if !first.SetAttribute("id", "f") || HasControlForm(world, control) {
		t.Fatal("pending duplicate ID retained a stale form owner")
	}
}

func BenchmarkExternalFormControlInit(b *testing.B) {
	for _, n := range []int{256, 512, 1024} {
		for _, kind := range []string{"before", "after"} {
			b.Run(kind+"/"+strconv.Itoa(n), func(b *testing.B) {
				form := "<form id=f></form>"
				input := strings.Repeat("<input type=checkbox form=f>", n)
				if kind == "before" {
					input = form + input
				} else {
					input = input + form
				}
				doc, err := parse.Parse(input)
				if err != nil {
					b.Fatal(err)
				}
				var state htmlRenderState
				state.Root = doc
				syncHTMLDocumentIndex(&state)
				b.ReportAllocs()
				for b.Loop() {
					for _, node := range doc.Children {
						if node.Data == "input" && state.htmlControlFromNode(1, node).FormID != "f" {
							b.Fatal("wrong form")
						}
					}
				}
			})
		}
	}
}
