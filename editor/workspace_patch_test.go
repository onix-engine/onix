package editor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/onix-engine/onix/internal/strictjson"
	"github.com/onix-engine/onix/project/compiler"
)

func TestWorkspacePatchArrayTail(t *testing.T) {
	data := []byte(`[0 , 1 , {"value":2} , 3 , {"int":9007199254740993, "text":"a,]\""}]`)
	patches := []DocumentPatch{
		{Pointer: "/0", Remove: true},
		{Pointer: "/0", Remove: true},
		{Pointer: "/1", Value: json.RawMessage(`30`)},
		{Pointer: "/0/value", Value: json.RawMessage(`20`)},
		{Pointer: "/0", Remove: true},
		{Pointer: "/0", Remove: true},
		{Pointer: "/0", Remove: true},
	}
	for i, want := range []string{
		`[1,{"value":2},3,{"int":9007199254740993,"text":"a,]\""}]`,
		`[{"value":2},3,{"int":9007199254740993,"text":"a,]\""}]`,
		`[{"value":2},30,{"int":9007199254740993,"text":"a,]\""}]`,
		`[{"value":20},30,{"int":9007199254740993,"text":"a,]\""}]`,
		`[30,{"int":9007199254740993,"text":"a,]\""}]`,
		`[{"int":9007199254740993,"text":"a,]\""}]`,
		`[]`,
	} {
		got, err := applyDocumentPatches(data, patches[:i+1])
		if err != nil {
			t.Fatal(err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, got); err != nil || compact.String() != want {
			t.Fatalf("after patch %d: got %s, want %s (%v)", i, got, want, err)
		}
	}
	for _, invalid := range []string{`[0,1`, `[0,]`, `[0] []`, `{"x":1} []`} {
		if _, err := applyDocumentPatches([]byte(invalid), patches[:1]); err == nil {
			t.Fatalf("accepted invalid input %q", invalid)
		}
	}
}

func TestWorkspacePatchBatchOrderAndPrecision(t *testing.T) {
	data := []byte(`{"items":[{"value":1},{"value":2},{"value":3}],"integer":9007199254740993,"a/b":{"~key":0}}`)
	patches := []DocumentPatch{
		{Pointer: "/items/0", Remove: true},
		{Pointer: "/items/0/value", Value: json.RawMessage(`20`)},
		{Pointer: "/items/1", Value: json.RawMessage(`{"value":30}`)},
		{Pointer: "/items/1/value", Value: json.RawMessage(`31`)},
		{Pointer: "/a~1b/~0key", Value: json.RawMessage(`4`)},
	}
	got, err := applyDocumentPatches(data, patches)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := strictjson.Read[map[string]json.RawMessage](got)
	if err != nil {
		t.Fatal(err)
	}
	var items []struct{ Value int }
	if err := json.Unmarshal(actual["items"], &items); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(items, []struct{ Value int }{{20}, {31}}) || string(actual["integer"]) != "9007199254740993" {
		t.Fatalf("patches changed order or integer precision: %s", got)
	}
	var escaped map[string]int
	if err := json.Unmarshal(actual["a/b"], &escaped); err != nil || escaped["~key"] != 4 {
		t.Fatalf("escaped pointer changed: %s (%v)", got, err)
	}
	if string(data) != `{"items":[{"value":1},{"value":2},{"value":3}],"integer":9007199254740993,"a/b":{"~key":0}}` {
		t.Fatal("patches mutated the immutable source")
	}
}

func TestWorkspacePatchReplacementAndMissingObjects(t *testing.T) {
	patches := []DocumentPatch{
		{Value: json.RawMessage(`{"items":[null]}`)},
		{Pointer: "/items/0/nested/value", Value: json.RawMessage(`1`)},
		{Pointer: "/items/0/nested/removed", Remove: true},
	}
	got, err := applyDocumentPatches([]byte(`invalid old document`), patches)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string][]map[string]map[string]int
	if err := json.Unmarshal(got, &value); err != nil || value["items"][0]["nested"]["value"] != 1 {
		t.Fatalf("replacement lost subsequent patches: %s (%v)", got, err)
	}
	for _, patch := range []DocumentPatch{
		{Pointer: "items/0", Value: json.RawMessage(`1`)},
		{Pointer: "/items/9", Remove: true},
		{Pointer: "/items/0", Value: json.RawMessage(`invalid`)},
		{Remove: true},
	} {
		if _, err := applyDocumentPatches(got, []DocumentPatch{patch}); err == nil {
			t.Fatalf("accepted invalid patch: %+v", patch)
		}
	}
}

func BenchmarkWorkspacePatchBatch(b *testing.B) {
	mod := compiler.ModSpec{Elements: make([]compiler.ModElementSpec, 1000)}
	for i := range mod.Elements {
		mod.Elements[i] = compiler.ModElementSpec{ID: fmt.Sprintf("part%d", i), Transform: compiler.ModTransformSpec{Position: []float32{float32(i), 0}}}
	}
	data, err := documentJSON(mod)
	if err != nil {
		b.Fatal(err)
	}
	run := func(name string, start, count int) {
		b.Run(name, func(b *testing.B) {
			patches := make([]DocumentPatch, count)
			for i := range patches {
				patches[i] = DocumentPatch{Pointer: fmt.Sprintf("/elements/%d/transform/position/0", start+i), Value: json.RawMessage(`1`)}
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := applyDocumentPatches(data, patches); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	for _, count := range []int{1, 8, 16} {
		run(fmt.Sprintf("fields_%d", count), 0, count)
	}
	run("last_element", len(mod.Elements)-1, 1)
}

func TestWorkspacePatchIndexedObject(t *testing.T) {
	data := []byte(`{"":0,"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":{},"d":40}`)
	got, err := applyDocumentPatches(data, []DocumentPatch{
		{Pointer: "/b", Remove: true},
		{Pointer: "/i/nested", Value: json.RawMessage("10")},
		{Pointer: "/b", Value: json.RawMessage("20")},
		{Pointer: "/", Remove: true},
		{Pointer: "/b", Value: json.RawMessage("21")},
		{Pointer: "/", Value: json.RawMessage("42")},
		{Pointer: "/missing", Remove: true},
	})
	const want = `{"":42,"a":1,"b":21,"c":3,"d":40,"e":5,"f":6,"g":7,"h":8,"i":{"nested":10}}`
	if err != nil || string(bytes.TrimSpace(got)) != want {
		t.Fatalf("indexed patch got %s, want %s (%v)", got, want, err)
	}
}
