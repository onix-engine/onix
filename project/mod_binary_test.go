package project

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/internal/typedbin"
)

func TestModulePlanMapDecoders(t *testing.T) {
	// Read all map types, including authoring fields stripped by MarshalModulePlan.
	writable := true
	plan := ProjectPlan{
		Spec: ProjectSpec{Entry: "main", Types: map[ValueType]ValueSchema{
			"stats": {Fields: map[string]ValueType{"score": IntValue}},
		}},
		Mods: []ModPlan{{Spec: ModSpec{
			Resources: map[string]ModResourceSpec{"hero": {Kind: "texture", Path: "hero.png"}},
			Slots:     map[string]SlotSpec{"score": {Type: IntValue, Writable: &writable}},
		}}},
		Scenes: []ScenePlan{{ID: "main", Spec: SceneSpec{Modules: []ModInstanceSpec{
			{Slots: map[string]rawSlotValue{"score": rawSlotValue("12")}},
		}}}},
	}
	data, err := typedbin.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadModulePlan(fstest.MapFS{ModulePlanFile: {Data: data}})
	if err != nil || !reflect.DeepEqual(got, &plan) {
		t.Fatalf("read module maps: %+v, %v", got, err)
	}
}

func TestModuleBinaryPlanRoundTripAndRejectsInvalidData(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json":     {Data: []byte(`{"entry":"main.json","scenes":["main.json"]}`)},
		"resources/scenes/main.json": {Data: []byte(`{"modules":[{"id":"first","mod":"empty"},{"id":"second","mod":"empty"}]}`)},
		"empty/mod.json":             {Data: []byte(`{"slots":{"value":{"type":"number","default":12}},"elements":[{"id":"child","components":{"size":[10,10]}}]}`)},
	}
	plan, err := CompileProject(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	data, err := MarshalModulePlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !typedbin.IsEncoded(data) {
		t.Fatal("plan is not typed binary")
	}
	decoded, err := ReadModulePlan(fstest.MapFS{ModulePlanFile: {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Scenes[0].Spec.Modules) != 2 || len(plan.Mods[0].Spec.Elements) != 1 || len(plan.Mods[0].Spec.Slots) != 1 {
		t.Fatal("marshaling modified the authoring plan")
	}
	if decoded.Scenes[0].Spec.Modules != nil || decoded.Mods[0].Spec.Elements != nil || decoded.Mods[0].Spec.Slots != nil {
		t.Fatal("binary plan contains duplicate authoring data")
	}
	plan.Scenes[0].Spec.Modules = nil
	plan.Mods[0].Spec.Elements = nil
	plan.Mods[0].Spec.Slots = nil
	if !reflect.DeepEqual(plan, decoded) {
		t.Fatal("resolved plan changed")
	}
	for _, bad := range [][]byte{data[:8], append(append([]byte(nil), data...), 1), []byte(`{"modules":[]}`)} {
		if _, err := ReadModulePlan(fstest.MapFS{ModulePlanFile: {Data: bad}}); err == nil {
			t.Fatal("invalid binary accepted")
		}
	}
	plan.Entry = 4
	bad, err := MarshalModulePlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadModulePlan(fstest.MapFS{ModulePlanFile: {Data: bad}}); err == nil {
		t.Fatal("invalid entry index accepted")
	}
}
