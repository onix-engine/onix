//go:build onix_release

package project

import (
	"testing"
	"testing/fstest"
)

func TestReleaseRequiresPackagedProject(t *testing.T) {
	if _, _, err := openModuleAuthoringProject(); err == nil {
		t.Fatal("release accepted authoring files")
	}
	if _, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: []byte("{}")}}); err == nil {
		t.Fatal("release accepted JSON as a compiled project")
	}
}
