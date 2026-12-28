package compiler

import (
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/physics"
	"github.com/onix-engine/onix/project"
)

func modWorldMatrix(t project.ModTransform) mgl32.Mat4 {
	rotation := mgl32.QuatRotate(t.Rotation[2], mgl32.Vec3{0, 0, 1}).Mul(mgl32.QuatRotate(t.Rotation[1], mgl32.Vec3{0, 1, 0})).Mul(mgl32.QuatRotate(t.Rotation[0], mgl32.Vec3{1, 0, 0}))
	return mgl32.Translate3D(t.Position[0], t.Position[1], t.Position[2]).Mul4(rotation.Mat4()).Mul4(mgl32.Scale3D(t.Scale[0], t.Scale[1], t.Scale[2]))
}

func validateModPhysicsTransforms(mod *project.CompiledMod, placement mgl32.Mat4) error {
	root := placement.Mul4(modWorldMatrix(mod.Transform))
	validate := func(matrix mgl32.Mat4, content project.ModComponents) error {
		if content.RigidBody2D == nil && content.RigidBody3D == nil {
			return nil
		}
		return physics.ValidateBodyTransform(matrix, content.RigidBody2D != nil)
	}
	if err := validate(root, mod.Components); err != nil {
		return err
	}
	matrices := make([]mgl32.Mat4, len(mod.Elements))
	for i, element := range mod.Elements {
		parent := root
		if element.Parent >= 0 {
			parent = matrices[element.Parent]
		}
		matrices[i] = parent.Mul4(modWorldMatrix(element.Transform))
		if err := validate(matrices[i], element.Components); err != nil {
			return errutil.Wrap("element "+element.ID+": ", err)
		}
	}
	return nil
}
