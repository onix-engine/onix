//go:build !onix_release

package project

import (
	"strings"
	"testing"
)

func TestPhysics3DRejectsDynamicTriangleMesh(t *testing.T) {
	body := NewRigidBody3DSpec()
	mesh := NewTriangleMeshCollider3DSpec()
	if err := validatePhysics3DComponents("test", "terrain", ModComponents{RigidBody3D: &body, TriangleMeshCollider3D: &mesh}); err == nil || !strings.Contains(err.Error(), "dynamic") {
		t.Fatalf("expected dynamic triangle mesh validation error, got %v", err)
	}
}
