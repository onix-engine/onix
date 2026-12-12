package physics

import (
	"math"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

type Runtime2D struct {
	Simulation    *World
	syncedWorld   *World
	changes       physicsBodyChanges
	syncedInputs  physicsInputs
	frame         uint64
	managedBodies int
	syncedTick    ecs.Tick
}

func NewRuntime2D() *Runtime2D {
	return &Runtime2D{Simulation: NewWorld()}
}

func StepSystem2D(name string) ecs.SystemConfig {
	if name == "" {
		name = "step_physics_2d"
	}
	return ecs.SystemConfig{Name: name, System: stepECS2D}
}

func stepECS2D(context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	world := context.World
	runtime, ok := world.GetResource[*Runtime2D]()
	if !ok || runtime == nil {
		runtime = NewRuntime2D()
		world.InsertResource(runtime)
	}
	if runtime.Simulation == nil {
		runtime.Simulation = NewWorld()
	}
	runtime.frame++
	if runtime.frame == 0 {
		runtime.frame = 1
	}
	inputs := physicsInputs2D(world)
	fullSync := runtime.syncedWorld != runtime.Simulation || inputs.bodyTopologyChanged(runtime.syncedInputs)
	if !fullSync && inputs.bodyChanged(runtime.syncedInputs) {
		entities := runtime.changes.collect[RigidBody2D](world, runtime.syncedTick, inputs, runtime.syncedInputs)
		for _, entity := range entities {
			body := world.GetRef[RigidBody2D](entity).body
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
		runtime.syncECSColliders[Circle](world)
		runtime.syncECSColliders[Box](world)
		runtime.syncECSColliders[Segment](world)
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
	runtime.syncedInputs = physicsInputs2D(world)
	runtime.syncedWorld = runtime.Simulation
	runtime.syncedTick = world.ChangeTick()
	return nil
}

func (runtime *Runtime2D) syncBodies(world *ecs.World, entities []ecs.Entity) error {
	query := world.Query2[RigidBody2D, scene.Transform]()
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
			runtime.Simulation.writes.link[RigidBody2D](world, entity)
		}
		bodyAccess := access.A
		transformAccess := access.B

		value := bodyAccess.Get()
		component, transform := &value, transformAccess.Ref()
		component.normalize()
		pose, err := ecsWorldPose(world, entity, *transform, true)
		if err != nil {
			return err
		}
		position := Vector{X: float64(pose.Translation.X()), Y: float64(pose.Translation.Y())}
		rotation := transformRotationZ(pose)
		created := !component.body.Valid() || component.body.world != runtime.Simulation || component.body.state().userData != uint64(entity)
		if created {
			def := NewBodyDef(component.Type)
			def.Position, def.Rotation = position, rotation
			def.Velocity, def.AngularVelocity = component.Velocity, component.AngularVelocity
			def.Mass, def.Inertia, def.GravityScale = component.Mass, component.Inertia, component.GravityScale
			def.LinearDamping, def.AngularDamping = component.LinearDamping, component.AngularDamping
			def.FixedRotation, def.UserData = component.FixedRotation, uint64(entity)
			component.body = runtime.Simulation.CreateBody(def)
			component.body.state().managed = true
			component.initialized = true
		} else {
			state := component.body.state()
			if component.Type != BodyDynamic || position != component.lastPosition || rotation != component.lastRotation {
				runtime.Simulation.setPose(state, position, rotation)
			}
			runtime.Simulation.setBodyType(state, component.Type)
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
		state.torque += component.Torque
		if component.Impulse != (Vector{}) && state.bodyType == BodyDynamic {
			state.velocity = state.velocity.Add(component.Impulse.Mul(state.inverseMass))
		}
		component.Force, component.Torque, component.Impulse = Vector{}, 0, Vector{}
		poseChanged := state.position != position || state.rotation != rotation
		if created || poseChanged || position != component.lastPosition || rotation != component.lastRotation ||
			state.velocity != component.Velocity || state.angularVelocity != component.AngularVelocity ||
			transform.Rotation.Len() == 0 || !world.Has[scene.Parent](entity) && transform.Rotation != mgl32.QuatRotate(float32(state.rotation), mgl32.Vec3{0, 0, 1}) {
			runtime.Simulation.writes.record(uint64(entity), poseChanged)
		}
		component.lastPosition, component.lastRotation = state.position, state.rotation
		if value != bodyAccess.Get() {
			*bodyAccess.Mut() = value
		}
	}
	return nil
}

func (runtime *Runtime2D) syncECSColliders[S Shape2D](world *ecs.World) {
	for entity, access := range world.Query2[RigidBody2D, Collider2D[S]]().All {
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
			state = runtime.Simulation.colliderState(collider.handle.id)
			state.managed = true
		} else {
			boundsChanged := state.setColliderShape(collider.Shape)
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

func (runtime *Runtime2D) sweepManagedColliders() {
	for index := range runtime.Simulation.colliders {
		state := &runtime.Simulation.colliders[index]
		if state.alive && state.managed && state.touched != runtime.frame {
			runtime.Simulation.removeColliderIndex(uint32(index))
		}
	}
}

func (runtime *Runtime2D) sweepManagedBodies() {
	for index := range runtime.Simulation.bodies {
		state := &runtime.Simulation.bodies[index]
		if state.alive && state.managed && state.touched != runtime.frame {
			body := Body{world: runtime.Simulation, id: makeBodyID(uint32(index), state.generation)}
			runtime.Simulation.RemoveBody(body)
		}
	}
}

func (runtime *Runtime2D) writeBodies(world *ecs.World) {
	writes := &runtime.Simulation.writes
	if len(writes.entities) == 0 {
		return
	}
	writes.includeDependents()
	for entity, access := range world.Query2[RigidBody2D, scene.Transform]().In(writes.entities).All {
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
			!world.Has[scene.Parent](entity) &&
			pose.Translation[0] == float32(state.position.X) && pose.Translation[1] == float32(state.position.Y) &&
			pose.Rotation == mgl32.QuatRotate(float32(state.rotation), mgl32.Vec3{0, 0, 1}) {
			continue
		}
		component.Velocity, component.AngularVelocity = state.velocity, state.angularVelocity
		transform.Translation[0], transform.Translation[1] = float32(state.position.X), float32(state.position.Y)
		transform.Rotation = mgl32.QuatRotate(float32(state.rotation), mgl32.Vec3{0, 0, 1})
		local, rounded := ecsLocalPhysicsPose(world, entity, *transform)
		*transform = local
		// Compare against the pose actually written to float32 ECS storage so
		// rounding is not interpreted as a teleport on the next fixed step.
		component.lastPosition = V(float64(rounded.Translation[0]), float64(rounded.Translation[1]))
		component.lastRotation = transformRotationZ(rounded)
		if value != bodyAccess.Get() {
			*bodyAccess.Mut() = value
		}
		if pose != transformAccess.Get() {
			*transformAccess.Mut() = pose
		}
	}
	writes.reset()
}

func (runtime *Runtime2D) writeEvents(world *ecs.World) {
	for _, event := range runtime.Simulation.Events() {
		entityA, entityB := ecs.Entity(event.UserDataA), ecs.Entity(event.UserDataB)
		if entityA != 0 {
			world.WriteMessage(CollisionMessage2D{
				Phase: event.Phase, Entity: entityA, Other: entityB,
				Collider: event.ColliderA, OtherCollider: event.ColliderB,
				CollisionType: event.CollisionTypeA, OtherType: event.CollisionTypeB,
				Normal: event.Normal, Point: event.Point, Penetration: event.Penetration,
			})
		}
		if entityB != 0 {
			world.WriteMessage(CollisionMessage2D{
				Phase: event.Phase, Entity: entityB, Other: entityA,
				Collider: event.ColliderB, OtherCollider: event.ColliderA,
				CollisionType: event.CollisionTypeB, OtherType: event.CollisionTypeA,
				Normal: event.Normal.Mul(-1), Point: event.Point, Penetration: event.Penetration,
			})
		}
	}
}

func transformRotationZ(transform scene.Transform) float64 {
	rotation := transform.Rotation
	if rotation.Len() == 0 {
		return 0
	}
	matrix := rotation.Normalize().Mat4()
	return math.Atan2(float64(matrix[1]), float64(matrix[0]))
}
