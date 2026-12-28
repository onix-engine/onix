package project

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/internal/typedbin"
)

func TestCompiledProjectMapDecoders(t *testing.T) {
	compiled := CompiledProject{
		Spec:   ProjectSpec{Entry: "main", Types: map[ValueType]ValueSchema{"stats": {Fields: map[string]ValueType{"score": IntValue}}}},
		Scenes: []CompiledScene{{ID: "main"}},
	}
	data, err := typedbin.Marshal(compiled)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: data}})
	if err != nil || !reflect.DeepEqual(got, &compiled) {
		t.Fatalf("read module maps: %+v, %v", got, err)
	}
}
