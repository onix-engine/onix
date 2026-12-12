package typedbin

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/onix-engine/onix/mgl32"
)

func TestGeometryWireFormat(t *testing.T) {
	// Encoded before the geometry types moved into Onix.
	data := []byte("ONIXBIN2\x76\x27\xbf\x25\xcf\x8f\x90\xde\x00\x00\x80\x3f\x00\x00\x00\x40\x00\x00\x40\x40")
	got, err := Unmarshal[mgl32.Vec3](data)
	if err != nil || got != (mgl32.Vec3{1, 2, 3}) {
		t.Fatalf("decode geometry: %v, %v", got, err)
	}
	encoded, err := Marshal(got)
	if err != nil || !bytes.Equal(encoded, data) {
		t.Fatalf("encode geometry: %x, %v", encoded, err)
	}
}

func TestResourceMapDecoders(t *testing.T) {
	type entry struct {
		Label  *string
		Values []struct{}
	}
	type lookup = map[string]map[int]entry
	label := "resource"
	want := lookup{
		"missing": nil,
		"empty":   {},
		"items": {
			1: {Label: &label, Values: make([]struct{}, 3)},
			2: {},
			3: {Values: []struct{}{}},
		},
	}
	data, err := Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	decoders := []MapDecoder{Map[string, map[int]entry], Map[int, entry]}
	got, err := UnmarshalResource[lookup](data, decoders...)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %#v, error %v", got, err)
	}
	if _, err := UnmarshalResource[lookup](data, decoders[0]); err == nil {
		t.Fatal("accepted a missing nested map decoder")
	}
	if _, err := UnmarshalResource[lookup](data[:len(data)-1], decoders...); err == nil {
		t.Fatal("accepted truncated map data")
	}
}

type recursiveValue struct {
	Optional *string
	Lookup   map[string][]int
	Name     string
	Values   []uint16
	Empty    []byte
	Children []recursiveValue
	Count    int
	Ratio    float32
	Enabled  bool
}

func TestRoundTrip(t *testing.T) {
	optional := "present"
	want := recursiveValue{
		Name: "root", Count: -42, Enabled: true, Ratio: 0.75, Optional: &optional,
		Values: []uint16{1, 255, 65535}, Empty: []byte{},
		Lookup:   map[string][]int{"second": nil, "first": {1, -2, 3}},
		Children: []recursiveValue{{Name: "child"}},
	}
	data, err := Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal[recursiveValue](data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded value = %#v, want %#v", got, want)
	}
	if got.Empty == nil {
		t.Fatal("non-nil empty slice became nil")
	}
}

func TestMarshalIsDeterministic(t *testing.T) {
	first := recursiveValue{Lookup: map[string][]int{"z": {3}, "a": {1}, "m": {2}}}
	second := recursiveValue{Lookup: map[string][]int{"m": {2}, "z": {3}, "a": {1}}}
	left, err := Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	right, err := Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(left, right) {
		t.Fatal("equivalent maps produced different encodings")
	}
}

func TestByteSliceWireFormat(t *testing.T) {
	type octet uint8
	type blob []octet
	for _, tc := range []struct {
		value   blob
		payload []byte
	}{
		{nil, []byte{0}},
		{blob{}, []byte{1}},
		{blob{0, 127, 128, 255}, []byte{5, 0, 127, 128, 255}},
	} {
		data, err := Marshal(tc.value)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data[headerSize:], tc.payload) {
			t.Fatalf("encoded %v as %x, want %x", tc.value, data[headerSize:], tc.payload)
		}
		got, err := Unmarshal[blob](data)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Unmarshal[blob](data[:len(data)-1]); err == nil {
			t.Fatal("accepted truncated byte slice")
		}
		clear(data[headerSize:])
		if !reflect.DeepEqual(got, tc.value) {
			t.Fatalf("decoded %v, want %v after clearing input", got, tc.value)
		}
	}
}

func TestUnmarshalRejectsWrongSchemaAndCorruption(t *testing.T) {
	data, err := Marshal(recursiveValue{Name: "value"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Unmarshal[string](data); err == nil {
		t.Fatal("wrong target schema was accepted")
	}
	for _, corrupt := range [][]byte{nil, data[:len(data)-1], append(append([]byte(nil), data...), 1)} {
		if _, err := Unmarshal[recursiveValue](corrupt); err == nil {
			t.Fatalf("corrupt data of length %d was accepted", len(corrupt))
		}
	}
}

func TestMarshalRejectsUnsupportedAndCyclicTypes(t *testing.T) {
	type unsupported struct{ Value complex64 }
	if _, err := Marshal(unsupported{}); err == nil {
		t.Fatal("unsupported field type was accepted")
	}
	type node struct{ Next *node }
	value := &node{}
	value.Next = value
	if _, err := Marshal(value); err == nil {
		t.Fatal("cyclic value was accepted")
	}
}

func TestMapScratchKeepsSparseEntriesIndependent(t *testing.T) {
	type key struct {
		Name string
		Rank int
	}
	optional := "present"
	want := map[key]recursiveValue{
		{Name: "named"}: {Name: "populated", Optional: &optional, Values: []uint16{1, 2}, Lookup: map[string][]int{"one": {1}}},
		{Rank: 3}:       {},
		{}:              {Empty: []byte{}, Lookup: map[string][]int{}},
	}
	for range 50 {
		data, err := Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Unmarshal[map[key]recursiveValue](data)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("map scratch leaked a preceding entry: %#v", got)
		}
	}
}

func TestMapScratchReusePreservesResults(t *testing.T) {
	want := map[string]map[string]int{
		strings.Repeat("a", 8192): {"one": 1, "two": 2},
		"b":                       {"three": 3},
	}
	for worker := range 8 {
		t.Run(string(rune('A'+worker)), func(t *testing.T) {
			t.Parallel()
			data, err := Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := bytes.Clone(data)
			for range 20 {
				other, err := Marshal(map[string]string{strings.Repeat("z", 16384): "other"})
				if err != nil {
					t.Fatal(err)
				}
				clear(other)
				again, err := Marshal(want)
				if err != nil || !bytes.Equal(again, snapshot) || !bytes.Equal(data, snapshot) {
					t.Fatalf("encoding changed across scratch reuse: %v", err)
				}
			}
			got, err := Unmarshal[map[string]map[string]int](data)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("nested map round trip failed: %v", err)
			}
		})
	}
}

func TestMapKeyErrorDoesNotPoisonScratch(t *testing.T) {
	type key struct {
		Next *key
	}
	cyclic := new(key)
	cyclic.Next = cyclic
	if _, err := Marshal(map[*key]int{cyclic: 1}); err == nil {
		t.Fatal("cyclic map key was accepted")
	}
	leaf := new(key)
	data, err := Marshal(map[*key]int{leaf: 2})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal[map[*key]int](data)
	if err != nil || len(got) != 1 {
		t.Fatalf("scratch reuse after map key failure: %v", err)
	}
	for item, value := range got {
		if item == nil || item.Next != nil || value != 2 {
			t.Fatalf("unexpected decoded map entry: %+v = %d", item, value)
		}
	}
}

func FuzzUnmarshal(f *testing.F) {
	seed, err := Marshal(recursiveValue{Name: "seed", Values: []uint16{1, 2, 3}})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed)
	f.Add([]byte("not typed binary"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = Unmarshal[recursiveValue](data)
	})
}
