package project

import (
	"testing"
	"testing/fstest"
)

var resourceFeatureTestCalls [2]uint8
var resourceFeatureTestCallCount int

type resourceFeatureTestFirst struct{}

func (resourceFeatureTestFirst) ConfigureResources(ResourceLoadContext, ResourceEntries) error {
	resourceFeatureTestCalls[resourceFeatureTestCallCount] = 1
	resourceFeatureTestCallCount++
	return nil
}

type resourceFeatureTestSecond struct{}

func (resourceFeatureTestSecond) ConfigureResources(ResourceLoadContext, ResourceEntries) error {
	resourceFeatureTestCalls[resourceFeatureTestCallCount] = 2
	resourceFeatureTestCallCount++
	return nil
}

func TestResourceFeatureSetConfiguresFeaturesInOrder(t *testing.T) {
	resourceFeatureTestCallCount = 0
	feature := ResourceFeatureSet[resourceFeatureTestFirst, resourceFeatureTestSecond]{}
	if err := feature.ConfigureResources(ResourceLoadContext{}, ResourceEntries{}); err != nil {
		t.Fatal(err)
	}
	if resourceFeatureTestCallCount != 2 || resourceFeatureTestCalls != [2]uint8{1, 2} {
		t.Fatalf("feature calls = %v count=%d", resourceFeatureTestCalls, resourceFeatureTestCallCount)
	}
}

func TestResourceFeatureSetComposesWithoutAllocation(t *testing.T) {
	resourceFeatureTestCallCount = 0
	feature := ResourceFeatureSet[resourceFeatureTestFirst, resourceFeatureTestSecond]{}
	if allocations := testing.AllocsPerRun(100, func() {
		resourceFeatureTestCallCount = 0
		_ = feature.ConfigureResources(ResourceLoadContext{}, ResourceEntries{})
	}); allocations != 0 {
		t.Fatalf("resource feature composition allocated %.0f objects", allocations)
	}
	if resourceFeatureTestCallCount != 2 || resourceFeatureTestCalls != [2]uint8{1, 2} {
		t.Fatalf("feature calls = %v count=%d", resourceFeatureTestCalls, resourceFeatureTestCallCount)
	}
}

func TestResourceFeatureReadsOnlyModuleFiles(t *testing.T) {
	source := fstest.MapFS{
		"file":            {Data: []byte("root")},
		"nested/mod/file": {Data: []byte("private")},
	}
	store, err := OpenModResources(source, &CompiledMod{ID: "nested/mod"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Dispose()
	ctx := ResourceLoadContext{resources: store}
	if data, err := ctx.ReadFile("file"); err != nil || string(data) != "private" {
		t.Fatalf("module resource resolved to %q: %v", data, err)
	}
	blob, err := ctx.OpenBlob("file")
	if err != nil {
		t.Fatal(err)
	}
	defer blob.Close()
	if data, err := blob.Bytes(); err != nil || string(data) != "private" {
		t.Fatalf("module blob resolved to %q: %v", data, err)
	}
	if _, err := ctx.ReadFile("../../file"); err == nil {
		t.Fatal("read escaped module root")
	}
	if _, err := ctx.OpenBlob("../../file"); err == nil {
		t.Fatal("blob escaped module root")
	}
}
