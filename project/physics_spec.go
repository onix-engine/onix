package project

import (
	"errors"
	"math"
	"strconv"
	"strings"

	enginephysics "github.com/onix-engine/onix/physics"
)

type RigidBody2DSpec struct {
	Type            string     `json:"type,omitempty"`
	Mass            float64    `json:"mass,omitempty"`
	Inertia         float64    `json:"inertia,omitempty"`
	GravityScale    float64    `json:"gravityScale,omitempty"`
	LinearDamping   float64    `json:"linearDamping,omitempty"`
	AngularDamping  float64    `json:"angularDamping,omitempty"`
	Velocity        [2]float64 `json:"velocity,omitempty"`
	AngularVelocity float64    `json:"angularVelocity,omitempty"`
	FixedRotation   bool       `json:"fixedRotation,omitempty"`
}

func NewRigidBody2DSpec() RigidBody2DSpec {
	return RigidBody2DSpec{Type: "dynamic", Mass: 1, GravityScale: 1}
}

type Collider2DSettingsSpec struct {
	Friction      float64 `json:"friction,omitempty"`
	Restitution   float64 `json:"restitution,omitempty"`
	Sensor        bool    `json:"sensor,omitempty"`
	Group         int32   `json:"group,omitempty"`
	Categories    uint64  `json:"categories,omitempty"`
	Mask          uint64  `json:"mask,omitempty"`
	CollisionType uint32  `json:"collisionType,omitempty"`
}

func NewCollider2DSettingsSpec() Collider2DSettingsSpec {
	return Collider2DSettingsSpec{Friction: .5, Categories: math.MaxUint64, Mask: math.MaxUint64}
}

type CircleCollider2DSpec struct {
	Collider2DSettingsSpec
	Offset [2]float64 `json:"offset,omitempty"`
	Radius float64    `json:"radius,omitempty"`
}

func NewCircleCollider2DSpec() CircleCollider2DSpec {
	return CircleCollider2DSpec{Collider2DSettingsSpec: NewCollider2DSettingsSpec()}
}

type BoxCollider2DSpec struct {
	Collider2DSettingsSpec
	Offset   [2]float64 `json:"offset,omitempty"`
	Width    float64    `json:"width,omitempty"`
	Height   float64    `json:"height,omitempty"`
	Rotation float64    `json:"rotation,omitempty"`
}

func NewBoxCollider2DSpec() BoxCollider2DSpec {
	return BoxCollider2DSpec{Collider2DSettingsSpec: NewCollider2DSettingsSpec()}
}

type SegmentCollider2DSpec struct {
	Collider2DSettingsSpec
	Start  [2]float64 `json:"start"`
	End    [2]float64 `json:"end"`
	Radius float64    `json:"radius,omitempty"`
}

func NewSegmentCollider2DSpec() SegmentCollider2DSpec {
	return SegmentCollider2DSpec{Collider2DSettingsSpec: NewCollider2DSettingsSpec(), End: [2]float64{1, 0}}
}

func (spec RigidBody2DSpec) component() enginephysics.RigidBody2D {
	body := enginephysics.NewRigidBody2D(spec.bodyType())
	body.Mass, body.Inertia, body.GravityScale = spec.Mass, spec.Inertia, spec.GravityScale
	body.LinearDamping, body.AngularDamping = spec.LinearDamping, spec.AngularDamping
	body.Velocity = enginephysics.V(spec.Velocity[0], spec.Velocity[1])
	body.AngularVelocity, body.FixedRotation = spec.AngularVelocity, spec.FixedRotation
	return body
}

func (spec RigidBody2DSpec) bodyType() enginephysics.BodyType {
	switch strings.ToLower(strings.TrimSpace(spec.Type)) {
	case "static":
		return enginephysics.BodyStatic
	case "kinematic":
		return enginephysics.BodyKinematic
	default:
		return enginephysics.BodyDynamic
	}
}

func (spec Collider2DSettingsSpec) applyColliderSettings[S enginephysics.Shape2D](collider *enginephysics.Collider2D[S]) {
	collider.Friction, collider.Restitution, collider.Sensor = spec.Friction, spec.Restitution, spec.Sensor
	collider.Filter = enginephysics.NewFilter(spec.Group, spec.Categories, spec.Mask)
	collider.CollisionType = spec.CollisionType
}

func (spec SegmentCollider2DSpec) component() enginephysics.SegmentCollider2D {
	collider := enginephysics.NewCollider2D(enginephysics.Segment{
		Start: enginephysics.V(spec.Start[0], spec.Start[1]), End: enginephysics.V(spec.End[0], spec.End[1]), Radius: spec.Radius,
	})
	spec.Collider2DSettingsSpec.applyColliderSettings(&collider)
	return collider
}

// ValidatePhysics checks all collider and rigid body settings in the module.
func (components ModComponents) ValidatePhysics(name, id string) error {
	if err := validatePhysics2DComponents(name, id, components); err != nil {
		return err
	}
	return validatePhysics3DComponents(name, id, components)
}

func validatePhysics2DComponents(name, id string, components ModComponents) error {
	if components.RigidBody2D == nil && (components.CircleCollider2D != nil || components.BoxCollider2D != nil || components.SegmentCollider2D != nil) {
		return errors.New(name + " game object " + strconv.Quote(id) + " collider requires rigidBody2D")
	}
	if body := components.RigidBody2D; body != nil {
		switch strings.ToLower(strings.TrimSpace(body.Type)) {
		case "", "dynamic", "static", "kinematic":
		default:
			return errors.New(name + " game object " + strconv.Quote(id) + " has unsupported rigidBody2D type " + strconv.Quote(body.Type))
		}
		if !finitePositive(body.Mass) || body.Inertia < 0 || !finite(body.Inertia) || !finite(body.GravityScale) || body.LinearDamping < 0 || !finite(body.LinearDamping) || body.AngularDamping < 0 || !finite(body.AngularDamping) || !finite(body.Velocity[0]) || !finite(body.Velocity[1]) || !finite(body.AngularVelocity) {
			return errors.New(name + " game object " + strconv.Quote(id) + " has invalid rigidBody2D values")
		}
	}
	if collider := components.CircleCollider2D; collider != nil {
		if collider.Radius < 0 || !finite(collider.Radius) || !finite(collider.Offset[0]) || !finite(collider.Offset[1]) {
			return errors.New(name + " game object " + strconv.Quote(id) + " has invalid circleCollider2D shape")
		}
		if err := validateColliderSettings(name, id, "circleCollider2D", collider.Collider2DSettingsSpec); err != nil {
			return err
		}
	}
	if collider := components.BoxCollider2D; collider != nil {
		if collider.Width < 0 || collider.Height < 0 || !finite(collider.Width) || !finite(collider.Height) || !finite(collider.Offset[0]) || !finite(collider.Offset[1]) || !finite(collider.Rotation) {
			return errors.New(name + " game object " + strconv.Quote(id) + " has invalid boxCollider2D shape")
		}
		if err := validateColliderSettings(name, id, "boxCollider2D", collider.Collider2DSettingsSpec); err != nil {
			return err
		}
	}
	if collider := components.SegmentCollider2D; collider != nil {
		if collider.Start == collider.End || collider.Radius < 0 || !finite(collider.Start[0]) || !finite(collider.Start[1]) || !finite(collider.End[0]) || !finite(collider.End[1]) || !finite(collider.Radius) {
			return errors.New(name + " game object " + strconv.Quote(id) + " has invalid segmentCollider2D shape")
		}
		if err := validateColliderSettings(name, id, "segmentCollider2D", collider.Collider2DSettingsSpec); err != nil {
			return err
		}
	}
	return nil
}

func validateColliderSettings(name, id, component string, spec Collider2DSettingsSpec) error {
	if spec.Friction < 0 || !finite(spec.Friction) || spec.Restitution < 0 || spec.Restitution > 1 || !finite(spec.Restitution) {
		return errors.New(name + " game object " + strconv.Quote(id) + " has invalid " + component + " material")
	}
	return nil
}

type RigidBody3DSpec struct {
	Type            string     `json:"type,omitempty"`
	Mass            float64    `json:"mass,omitempty"`
	Inertia         float64    `json:"inertia,omitempty"`
	GravityScale    float64    `json:"gravityScale,omitempty"`
	LinearDamping   float64    `json:"linearDamping,omitempty"`
	AngularDamping  float64    `json:"angularDamping,omitempty"`
	Velocity        [3]float64 `json:"velocity,omitempty"`
	AngularVelocity [3]float64 `json:"angularVelocity,omitempty"`
	FixedRotation   bool       `json:"fixedRotation,omitempty"`
}

func NewRigidBody3DSpec() RigidBody3DSpec {
	return RigidBody3DSpec{Type: "dynamic", Mass: 1, GravityScale: 1}
}

type Collider3DSettingsSpec struct {
	Friction      float64 `json:"friction,omitempty"`
	Restitution   float64 `json:"restitution,omitempty"`
	Sensor        bool    `json:"sensor,omitempty"`
	Group         int32   `json:"group,omitempty"`
	Categories    uint64  `json:"categories,omitempty"`
	Mask          uint64  `json:"mask,omitempty"`
	CollisionType uint32  `json:"collisionType,omitempty"`
}

func NewCollider3DSettingsSpec() Collider3DSettingsSpec {
	return Collider3DSettingsSpec{Friction: .5, Categories: math.MaxUint64, Mask: math.MaxUint64}
}

type TriangleMeshCollider3DSpec struct {
	Collider3DSettingsSpec
}

func NewTriangleMeshCollider3DSpec() TriangleMeshCollider3DSpec {
	return TriangleMeshCollider3DSpec{Collider3DSettingsSpec: NewCollider3DSettingsSpec()}
}

type ConvexHullCollider3DSpec struct {
	Collider3DSettingsSpec
}

func NewConvexHullCollider3DSpec() ConvexHullCollider3DSpec {
	return ConvexHullCollider3DSpec{Collider3DSettingsSpec: NewCollider3DSettingsSpec()}
}

type CompoundCollider3DSpec struct {
	Collider3DSettingsSpec
}

func NewCompoundCollider3DSpec() CompoundCollider3DSpec {
	return CompoundCollider3DSpec{Collider3DSettingsSpec: NewCollider3DSettingsSpec()}
}

func (spec RigidBody3DSpec) component() enginephysics.RigidBody3D {
	body := enginephysics.NewRigidBody3D(spec.bodyType())
	body.Mass, body.Inertia, body.GravityScale = spec.Mass, spec.Inertia, spec.GravityScale
	body.LinearDamping, body.AngularDamping = spec.LinearDamping, spec.AngularDamping
	body.Velocity = enginephysics.V3(spec.Velocity[0], spec.Velocity[1], spec.Velocity[2])
	body.AngularVelocity = enginephysics.V3(spec.AngularVelocity[0], spec.AngularVelocity[1], spec.AngularVelocity[2])
	body.FixedRotation = spec.FixedRotation
	return body
}

func (spec RigidBody3DSpec) bodyType() enginephysics.BodyType {
	switch strings.ToLower(strings.TrimSpace(spec.Type)) {
	case "static":
		return enginephysics.BodyStatic
	case "kinematic":
		return enginephysics.BodyKinematic
	default:
		return enginephysics.BodyDynamic
	}
}

func (spec Collider3DSettingsSpec) applyColliderSettings3D[S enginephysics.Shape3D](collider *enginephysics.Collider3D[S]) {
	collider.Friction, collider.Restitution, collider.Sensor = spec.Friction, spec.Restitution, spec.Sensor
	collider.Filter = enginephysics.NewFilter(spec.Group, spec.Categories, spec.Mask)
	collider.CollisionType = spec.CollisionType
}

func validatePhysics3DComponents(name, id string, components ModComponents) error {
	if components.RigidBody3D == nil && (components.TriangleMeshCollider3D != nil || components.ConvexHullCollider3D != nil || components.CompoundCollider3D != nil) {
		return errors.New(name + " game object " + strconv.Quote(id) + " collider requires rigidBody3D")
	}
	if body := components.RigidBody3D; body != nil {
		switch strings.ToLower(strings.TrimSpace(body.Type)) {
		case "", "dynamic", "static", "kinematic":
		default:
			return errors.New(name + " game object " + strconv.Quote(id) + " has unsupported rigidBody3D type " + strconv.Quote(body.Type))
		}
		if !finitePositive(body.Mass) || body.Inertia < 0 || !finite(body.Inertia) || !finite(body.GravityScale) || body.LinearDamping < 0 || !finite(body.LinearDamping) || body.AngularDamping < 0 || !finite(body.AngularDamping) || !finite(body.Velocity[0]) || !finite(body.Velocity[1]) || !finite(body.Velocity[2]) || !finite(body.AngularVelocity[0]) || !finite(body.AngularVelocity[1]) || !finite(body.AngularVelocity[2]) {
			return errors.New(name + " game object " + strconv.Quote(id) + " has invalid rigidBody3D values")
		}
		if components.TriangleMeshCollider3D != nil && body.bodyType() == enginephysics.BodyDynamic {
			return errors.New(name + " game object " + strconv.Quote(id) + " triangleMeshCollider3D cannot be attached to a dynamic rigidBody3D")
		}
	}
	if collider := components.TriangleMeshCollider3D; collider != nil {
		if err := validateColliderSettings3D(name, id, "triangleMeshCollider3D", collider.Collider3DSettingsSpec); err != nil {
			return err
		}
	}
	if collider := components.ConvexHullCollider3D; collider != nil {
		if err := validateColliderSettings3D(name, id, "convexHullCollider3D", collider.Collider3DSettingsSpec); err != nil {
			return err
		}
	}
	if collider := components.CompoundCollider3D; collider != nil {
		if err := validateColliderSettings3D(name, id, "compoundCollider3D", collider.Collider3DSettingsSpec); err != nil {
			return err
		}
	}
	return nil
}

func validateColliderSettings3D(name, id, component string, spec Collider3DSettingsSpec) error {
	if spec.Friction < 0 || !finite(spec.Friction) || spec.Restitution < 0 || spec.Restitution > 1 || !finite(spec.Restitution) {
		return errors.New(name + " game object " + strconv.Quote(id) + " has invalid " + component + " material")
	}
	return nil
}

func finite(value float64) bool         { return !math.IsNaN(value) && !math.IsInf(value, 0) }
func finitePositive(value float64) bool { return value > 0 && finite(value) }
