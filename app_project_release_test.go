//go:build onix_release

package onix

import "testing"

func TestReleaseRejectsAuthoringProject(t *testing.T) {
	if _, _, err := openModuleAuthoringProject(); err == nil {
		t.Fatal("release accepted authoring files")
	}
}
