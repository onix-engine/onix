//go:build onix_release

package project

import (
	"testing"
	"testing/fstest"
)

func TestReleaseRequiresPackagedModulePlan(t *testing.T) {
	if _, _, err := openModuleAuthoringProject(); err == nil {
		t.Fatal("release accepted authoring files")
	}
	if _, err := ReadModulePlan(fstest.MapFS{ModulePlanFile: {Data: []byte("{}")}}); err == nil {
		t.Fatal("release accepted JSON as a module plan")
	}
}
