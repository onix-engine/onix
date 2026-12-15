package physics

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

type Runtime3D struct {
	Simulation    *World3D
	syncedWorld   *World3D
	changes       physicsBodyChanges
	syncedInputs  physicsInputs
	frame         uint64
	managedBodies int
	syncedTick    ecs.Tick
}

func NewRuntime3D() *Runtime3D {
	return &Runtime3D{Simulation: NewWorld3D()}
}

func StepSystem3D(name string) ecs.SystemConfig {
	if name == "" {
		name = "step_physics_3d"
	}
	return ecs.SystemConfig{Name: name, System: stepECS3D}
}

func stepECS3D(context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	world := context.World
	runtime, ok := world.GetResource[*Runtime3D]()
	if !ok || runtime == nil {
		runtime = NewRuntime3D()
		world.InsertResource(runtime)
	}
	if runtime.Simulation == nil {
		runtime.Simulation = NewWorld3D()
	}
	runtime.frame++
	if runtime.frame == 0 {
		runtime.frame = 1
	}
	inputs := physicsInputs3D(world)
	fullSync := runtime.syncedWorld != runtime.Simulation || inputs.bodyTopologyChanged(runtime.syncedInputs)
	if !fullSync && inputs.bodyChanged(runtime.syncedInputs) {
		entities := runtime.changes.collect[RigidBody3D](world, runtime.syncedTick, inputs, runtime.syncedInputs)
		for _, entity := range entities {
			body := world.GetRef[RigidBody3D](entity).body
			state := body.state()
			if state == nil || body.world != runtime.Simulation || state.userData != uint64(entity) {
				fullSync = true
				break
			}
		}
		if !fullSync && len(entities) != 0 {
			if err := runtime.syncBodies(world, entities); err != nil {
				return err
			}
		}
	}
	if fullSync {
		runtime.Simulation.writes.resetTopology()
		if err := runtime.syncBodies(world, nil); err != nil {
			return err
		}
	}
	if fullSync || inputs.collidersChanged(runtime.syncedInputs) {
		runtime.syncECSColliders3D[Sphere](world)
		runtime.syncECSColliders3D[Box3D](world)
		runtime.syncECSColliders3D[Capsule](world)
		runtime.syncECSColliders3D[TriangleMesh](world)
		runtime.syncECSColliders3D[ConvexHull](world)
		runtime.syncECSColliders3D[Compound](world)
		runtime.sweepManagedColliders()
		if fullSync {
			runtime.sweepManagedBodies()
		}
	}
	delta := 1.0 / 60
	if time, ok := world.GetResource[*scene.Time](); ok && time != nil && time.Delta > 0 {
		delta = time.Delta.Seconds()
	}
	runtime.Simulation.Step(delta)
	runtime.writeBodies(world)
	runtime.writeEvents(world)
	runtime.syncedInputs = physicsInputs3D(world)
	runtime.syncedWorld = runtime.Simulation
	runtime.syncedTick = world.ChangeTick()
	return nil
}

func (runtime *Runtime3D) syncBodies(world *ecs.World, entities []ecs.Entity) error {
	query := world.Query2[RigidBody3D, scene.Transform]()
	if entities == nil {
		runtime.managedBodies = 0
	} else {
		query = query.In(entities)
	}
	for entity, access := range query.All {
		if !scene.IsActive(world, entity) {
			continue
		}
		if entities == nil {
			runtime.managedBodies++
			runtime.Simulation.writes.link[RigidBody3D](world, entity)
		}
		bodyAccess := access.A
		transformAccess := access.B

		value := bodyAccess.Get()
		component, transform := &value, transformAccess.Ref()
		component.normalize()
		pose, err := ecsWorldPose(world, entity, *transform, false)
		if err != nil {
			return err
		}
		position := vectorFromMGL(pose.Translation)
		rotation := quaternionFromMGL(pose.Rotation)
		created := !component.body.Valid() || component.body.world != runtime.Simulation || component.body.state().userData != uint64(entity)
		if created {
			def := NewBodyDef3D(component.Type)
			def.Position, def.Rotation = position, rotation
			def.Velocity, def.AngularVelocity = component.Velocity, component.AngularVelocity
			def.Mass, def.Inertia, def.GravityScale = component.Mass, component.Inertia, component.GravityScale
			def.LinearDamping, def.AngularDamping = component.LinearDamping, component.AngularDamping
			def.FixedRotation, def.UserData = component.FixedRotation, uint64(entity)
			component.body = runtime.Simulation.CreateBody(def)
			component.body.state().managed = true
		} else {
			state := component.body.state()
			if component.Type != BodyDynamic || position != component.lastPosition || rotation != component.lastRotation {
				runtime.Simulation.setPose(state, position, rotation)
			}
			component.body.setBodyType(state, component.Type)
			state.mass = component.Mass
			state.gravityScale = component.GravityScale
			state.linearDamping, state.angularDamping = component.LinearDamping, component.AngularDamping
			state.fixedRotation = component.FixedRotation
			if component.Inertia > 0 {
				state.inertia = component.Inertia
			}
			state.velocity, state.angularVelocity = component.Velocity, component.AngularVelocity
			state.updateInverseMass()
		}
		state := component.body.state()
		state.touched = runtime.frame
		state.force = state.force.Add(component.Force)
		state.torque = state.torque.Add(component.Torque)
		if component.Impulse != (Vector3D{}) && state.bodyType == BodyDynamic {
			state.velocity = state.velocity.Add(component.Impulse.Mul(state.inverseMass))
		}
		component.Force, component.Torque, component.Impulse = Vector3D{}, Vector3D{}, Vector3D{}
		poseChanged := state.position != position || state.rotation != rotation
		if created || poseChanged || position != component.lastPosition || rotation != component.lastRotation ||
			state.velocity != component.Velocity || state.angularVelocity != component.AngularVelocity ||
			transform.Rotation.Len() == 0 || !world.Has[scene.Parent](entity) && transform.Rotation != quaternionToMGL(state.rotation) {
			runtime.Simulation.writes.record(uint64(entity), poseChanged)
		}
		component.lastPosition, component.lastRotation = state.position, state.rotation
		if value != bodyAccess.Get() {
			*bodyAccess.Mut() = value
		}
	}
	return nil
}

func (runtime *Runtime3D) syncECSColliders3D[S Shape3D](world *ecs.World) {
	for entity, access := range world.Query2[RigidBody3D, Collider3D[S]]().All {
		if !scene.IsActive(world, entity) {
			continue
		}
		bodyAccess := access.A
		colliderAccess := access.B

		body, collider := bodyAccess.Ref(), colliderAccess.Ref()
		bodyIndex, owner := runtime.Simulation.resolveBody(body.body.id)
		if body.body.world != runtime.Simulation || owner == nil || owner.userData != uint64(entity) {
			continue
		}
		index, state := runtime.Simulation.resolveCollider(collider.handle.id)
		if collider.handle.world != runtime.Simulation || state == nil || state.bodyIndex != bodyIndex {
			definition := ColliderDef[S]{
				Shape: collider.Shape, Friction: max(collider.Friction, 0),
				Restitution: clamp(collider.Restitution, 0, 1), Sensor: collider.Sensor,
				Filter: collider.Filter.normalized(), CollisionType: collider.CollisionType,
			}
			collider = colliderAccess.Mut()
			collider.handle = runtime.Simulation.AddCollider(body.body, definition)
			state = runtime.Simulation.colliderState3D(collider.handle.id)
			state.managed = true
		} else {
			boundsChanged := runtime.Simulation.setColliderShape3D(state, collider.Shape)
			filter := collider.Filter.normalized()
			if boundsChanged || state.sensor != collider.Sensor || state.filter != filter {
				runtime.Simulation.markProxy(index, boundsChanged)
			}
			state.friction, state.restitution = max(collider.Friction, 0), clamp(collider.Restitution, 0, 1)
			state.sensor, state.filter, state.collisionType = collider.Sensor, filter, collider.CollisionType
		}
		state.touched = runtime.frame
	}
}

func (runtime *Runtime3D) sweepManagedColliders() {
	for index := range runtime.Simulation.colliders {
		state := &runtime.Simulation.colliders[index]
		if state.alive && state.managed && state.touched != runtime.frame {
			runtime.Simulation.removeColliderIndex(uint32(index))
		}
	}
}

func (runtime *Runtime3D) sweepManagedBodies() {
	for index := range runtime.Simulation.bodies {
		state := &runtime.Simulation.bodies[index]
		if state.alive && state.managed && state.touched != runtime.frame {
			body := Body3D{world: runtime.Simulation, id: makeBodyID3D(uint32(index), state.generation)}
			runtime.Simulation.RemoveBody(body)
		}
	}
}

func (runtime *Runtime3D) writeBodies(world *ecs.World) {
	writes := &runtime.Simulation.writes
	if len(writes.entities) == 0 {
		return
	}
	writes.includeDependents()
	for entity, access := range world.Query2[RigidBody3D, scene.Transform]().In(writes.entities).All {
		runtime.Simulation.stats.WritebackBodies++
		if !scene.IsActive(world, entity) {
			continue
		}
		bodyAccess := access.A
		transformAccess := access.B

		value, pose := bodyAccess.Get(), transformAccess.Get()
		component, transform := &value, &pose
		state := component.body.state()
		if state == nil {
			continue
		}
		if state.position == component.lastPosition && state.rotation == component.lastRotation &&
			state.velocity == component.Velocity && state.angularVelocity == component.AngularVelocity &&
			!world.Has[scene.Parent](entity) && pose.Translation == vectorToMGL(state.position) &&
			pose.Rotation == quaternionToMGL(state.rotation) {
			continue
		}
		component.Velocity, component.AngularVelocity = state.velocity, state.angularVelocity
		transform.Translation = vectorToMGL(state.position)
		transform.Rotation = quaternionToMGL(state.rotation)
		local, rounded := ecsLocalPhysicsPose(world, entity, *transform)
		*transform = local
		// Compare the next edit against the float32 pose actually written to ECS.
		component.lastPosition = vectorFromMGL(rounded.Translation)
		component.lastRotation = quaternionFromMGL(rounded.Rotation)
		if value != bodyAccess.Get() {
			*bodyAccess.Mut() = value
		}
		if pose != transformAccess.Get() {
			*transformAccess.Mut() = pose
		}
	}
	writes.reset()
}

func (runtime *Runtime3D) writeEvents(world *ecs.World) {
	for _, event := range runtime.Simulation.Events() {
		entityA, entityB := ecs.Entity(event.UserDataA), ecs.Entity(event.UserDataB)
		if entityA != 0 {
			world.WriteMessage(CollisionMessage3D{
				Phase: event.Phase, Entity: entityA, Other: entityB,
				Collider: event.ColliderA, OtherCollider: event.ColliderB,
				CollisionType: event.CollisionTypeA, OtherType: event.CollisionTypeB,
				Normal: event.Normal, Point: event.Point, Penetration: event.Penetration,
			})
		}
		if entityB != 0 {
			world.WriteMessage(CollisionMessage3D{
				Phase: event.Phase, Entity: entityB, Other: entityA,
				Collider: event.ColliderB, OtherCollider: event.ColliderA,
				CollisionType: event.CollisionTypeB, OtherType: event.CollisionTypeA,
				Normal: event.Normal.Mul(-1), Point: event.Point, Penetration: event.Penetration,
			})
		}
	}
}

func vectorFromMGL(value mgl32.Vec3) Vector3D {
	return V3(float64(value.X()), float64(value.Y()), float64(value.Z()))
}

func vectorToMGL(value Vector3D) mgl32.Vec3 {
	return mgl32.Vec3{float32(value.X), float32(value.Y), float32(value.Z)}
}

func quaternionFromMGL(value mgl32.Quat) Quaternion {
	if value.Len() == 0 {
		return QuaternionIdentity()
	}
	return Q(float64(value.X()), float64(value.Y()), float64(value.Z()), float64(value.W)).Normalize()
}

func quaternionToMGL(value Quaternion) mgl32.Quat {
	value = value.Normalize()
	return mgl32.Quat{W: float32(value.W), V: mgl32.Vec3{float32(value.X), float32(value.Y), float32(value.Z)}}
}
