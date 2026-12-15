package physics

import (
	"math"
	"slices"
)

type shapeKind uint8

const (
	shapeCircle shapeKind = iota
	shapeBox
	shapeSegment
)

type bodyState struct {
	position        Vector
	force           Vector
	velocity        Vector
	inertia         float64
	inverseInertia  float64
	quietTime       float64
	angularVelocity float64
	touched         uint64
	torque          float64
	mass            float64
	userData        uint64
	inverseMass     float64
	rotation        float64
	gravityScale    float64
	linearDamping   float64
	angularDamping  float64
	generation      uint32
	firstCollider   uint32 // slot index plus one, with zero as the end of the list
	fixedRotation   bool
	managed         bool
	alive           bool
	sleeping        bool
	bodyType        BodyType
	wakeContacts    bool
}

func (body *bodyState) updateInverseMass() {
	if body.fixedRotation {
		body.angularVelocity = 0
	}
	if body.bodyType != BodyDynamic {
		body.inverseMass, body.inverseInertia = 0, 0
		return
	}
	body.mass = max(body.mass, 1e-9)
	body.inverseMass = 1 / body.mass
	if body.fixedRotation || body.inertia <= 1e-9 || math.IsInf(body.inertia, 1) {
		body.inverseInertia = 0
	} else {
		body.inverseInertia = 1 / body.inertia
	}
}

type colliderState struct {
	filter        Filter
	a             Vector
	b             Vector
	restitution   float64
	radius        float64
	rotation      float64
	friction      float64
	touched       uint64
	bodyIndex     uint32
	generation    uint32
	collisionType uint32
	prevCollider  uint32
	nextCollider  uint32
	kind          shapeKind
	sensor        bool
	alive         bool
	managed       bool
}

type colliderPair struct {
	a int
	b int
}

type aabb struct {
	min Vector
	max Vector
}

type manifold struct {
	pair        colliderPair
	normal      Vector
	point       Vector
	penetration float64
	friction    float64
	sensor      bool
	points      [2]contactPoint
	pointCount  int
	generations [2]uint32
}

type contactPoint struct {
	position       Vector
	penetration    float64
	normalImpulse  float64
	tangentImpulse float64
	bounceVelocity float64
}

type World struct {
	broadphaseIndex
	writes physicsWriteback
	moving movingBodies

	events           []CollisionEvent
	active           []CollisionEvent
	velocityContacts []manifold
	contacts         []manifold

	bodies        []bodyState
	freeBodies    []uint32
	colliders     []colliderState
	freeColliders []uint32

	aabbs []aabb

	sleep   sleepState
	stats   StepStatistics
	Sleep   SleepConfig
	Gravity Vector

	contactDelta  float64
	Iterations    int
	CellSize      float64
	CollisionSlop float64
	Damping       float64
}

func NewWorld() *World {
	return &World{Gravity: Vector{Y: -9.81}, Iterations: 8, Damping: 1, CollisionSlop: .01, CellSize: 64}
}

// Reserve preserves existing bodies and contacts while reserving pools and
// estimated scratch capacity. Dense contacts or small cells can require more
// scratch; once warmed up, Step reuses that storage without allocations.
func (world *World) Reserve(bodyCount, colliderCount int) {
	if world == nil {
		return
	}
	world.bodies = growCapacity(world.bodies, bodyCount)
	world.moving.reserve(bodyCount)
	world.freeBodies = growCapacity(world.freeBodies, bodyCount)
	world.colliders = growCapacity(world.colliders, colliderCount)
	world.freeColliders = growCapacity(world.freeColliders, colliderCount)
	world.aabbs = growCapacity(world.aabbs, colliderCount)
	world.broadphaseIndex.reserve(colliderCount)
	world.contacts = growCapacity(world.contacts, colliderCount*4)
	world.velocityContacts = growCapacity(world.velocityContacts, colliderCount*4)
	world.active = growCapacity(world.active, colliderCount*4)
	world.events = growCapacity(world.events, colliderCount*4)
}

func growCapacity[T any](values []T, capacity int) []T {
	if cap(values) >= capacity {
		return values
	}
	return slices.Grow(values, capacity-len(values))
}

func (world *World) CreateBody(def BodyDef) Body {
	if world == nil {
		return Body{}
	}
	if def.Mass <= 0 || math.IsNaN(def.Mass) || math.IsInf(def.Mass, 0) {
		def.Mass = 1
	}
	if !def.gravitySet && def.GravityScale == 0 {
		def.GravityScale = 1
	}
	var index uint32
	if count := len(world.freeBodies); count != 0 {
		index = world.freeBodies[count-1]
		world.freeBodies = world.freeBodies[:count-1]
	} else {
		index = uint32(len(world.bodies))
		world.bodies = append(world.bodies, bodyState{})
	}
	state := &world.bodies[index]
	generation := state.generation
	if generation == 0 {
		generation = 1
	}
	*state = bodyState{
		generation: generation, alive: true, bodyType: def.Type,
		position: def.Position, rotation: def.Rotation, velocity: def.Velocity,
		angularVelocity: def.AngularVelocity, mass: def.Mass, inertia: def.Inertia,
		gravityScale: def.GravityScale, linearDamping: max(def.LinearDamping, 0),
		angularDamping: max(def.AngularDamping, 0), fixedRotation: def.FixedRotation,
		userData: def.UserData,
	}
	state.updateInverseMass()
	world.moving.set(index, def.Type)
	return Body{world: world, id: makeBodyID(index, generation)}
}

func (world *World) RemoveBody(body Body) bool {
	if world == nil || body.world != world {
		return false
	}
	index, state := world.resolveBody(body.id)
	if state == nil {
		return false
	}
	for state.firstCollider != 0 {
		world.removeColliderIndex(state.firstCollider - 1)
	}
	world.moving.set(index, BodyStatic)
	state.alive = false
	state.generation++
	if state.generation == 0 {
		state.generation = 1
	}
	world.freeBodies = append(world.freeBodies, index)
	return true
}

func (world *World) AddCollider[S Shape2D](body Body, def ColliderDef[S]) ColliderHandle[S] {
	if world == nil || body.world != world {
		return ColliderHandle[S]{}
	}
	bodyIndex, bodyState := world.resolveBody(body.id)
	if bodyState == nil {
		return ColliderHandle[S]{}
	}
	var index uint32
	if count := len(world.freeColliders); count != 0 {
		index = world.freeColliders[count-1]
		world.freeColliders = world.freeColliders[:count-1]
	} else {
		index = uint32(len(world.colliders))
		world.colliders = append(world.colliders, colliderState{})
		world.proxies = append(world.proxies, broadphaseProxy{})
		world.aabbs = append(world.aabbs, aabb{})
	}
	state := &world.colliders[index]
	generation := state.generation
	if generation == 0 {
		generation = 1
	}
	*state = colliderState{
		generation: generation, alive: true, bodyIndex: bodyIndex,
		nextCollider: bodyState.firstCollider,
		friction:     max(def.Friction, 0), restitution: clamp(def.Restitution, 0, 1),
		sensor: def.Sensor, filter: def.Filter.normalized(), collisionType: def.CollisionType,
	}
	state.setColliderShape(def.Shape)
	world.markProxy(index, true)
	if state.nextCollider != 0 {
		world.colliders[state.nextCollider-1].prevCollider = index + 1
	}
	bodyState.firstCollider = index + 1
	if bodyState.inertia <= 0 {
		bodyState.inertia = shapeInertia(*state, bodyState.mass)
		bodyState.updateInverseMass()
	}
	return ColliderHandle[S]{world: world, id: makeColliderID(index, generation)}
}

func (world *World) RemoveCollider[S Shape2D](collider ColliderHandle[S]) bool {
	if world == nil || collider.world != world {
		return false
	}
	index, state := world.resolveCollider(collider.id)
	if state == nil {
		return false
	}
	world.removeColliderIndex(index)
	return true
}

func (world *World) removeColliderIndex(index uint32) {
	world.markProxy(index, false)
	state := &world.colliders[index]
	body := &world.bodies[state.bodyIndex]
	Body{world: world, id: makeBodyID(state.bodyIndex, body.generation)}.wake(body)
	if state.prevCollider == 0 {
		body.firstCollider = state.nextCollider
	} else {
		world.colliders[state.prevCollider-1].nextCollider = state.nextCollider
	}
	if state.nextCollider != 0 {
		world.colliders[state.nextCollider-1].prevCollider = state.prevCollider
	}
	state.alive = false
	state.generation++
	if state.generation == 0 {
		state.generation = 1
	}
	world.freeColliders = append(world.freeColliders, index)
}

func (world *World) Body(id BodyID) Body {
	if world == nil || world.bodyState(id) == nil {
		return Body{}
	}
	return Body{world: world, id: id}
}

func (world *World) Events() []CollisionEvent {
	if world == nil {
		return nil
	}
	return world.events
}

func (world *World) Step(delta float64) {
	if world == nil || delta <= 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		return
	}
	world.stats = StepStatistics{}
	world.beginSleep()
	world.integrateVelocities(delta)
	world.buildContacts()
	world.solveContacts(delta)
	world.stats.CandidatePairs = len(world.pairs)
	world.finishSleep(delta)
	world.buildEvents()
}

func (world *World) integrateVelocities(delta float64) {
	stepDamping := dampingFactor(world.Damping, delta)
	bodies := world.bodies
	for _, index := range world.moving.indices {
		body := &bodies[index]
		if body.sleeping {
			continue
		}
		if body.bodyType == BodyDynamic {
			acceleration := world.Gravity.Mul(body.gravityScale).Add(body.force.Mul(body.inverseMass))
			velocity := body.velocity.Add(acceleration.Mul(delta))
			angular := body.angularVelocity + body.torque*body.inverseInertia*delta
			if stepDamping != 1 || body.linearDamping != 0 || body.angularDamping != 0 {
				velocity = velocity.Mul(stepDamping / (1 + body.linearDamping*delta))
				angular *= stepDamping / (1 + body.angularDamping*delta)
			}
			world.setMotion(body, velocity, angular)
			body.force, body.torque = Vector{}, 0
		}
	}
}

func (world *World) integratePositions(delta float64) {
	bodies := world.bodies
	for _, index := range world.moving.indices {
		body := &bodies[index]
		if body.sleeping {
			continue
		}
		rotation := body.rotation
		if !body.fixedRotation {
			rotation += body.angularVelocity * delta
		}
		world.setPose(body, body.position.Add(body.velocity.Mul(delta)), rotation)
	}
}

func (world *World) solveContacts(delta float64) {
	iterations := max(world.Iterations, 1)
	world.solveVelocities(delta, true)
	// Advance with constrained velocities so static friction also prevents
	// gravity from accumulating tangential displacement on resting slopes.
	world.integratePositions(delta)
	world.buildContacts()
	// Resolve new impacts before position correction changes their lever arms.
	world.solveVelocities(delta, false)
	if !world.hasSolids {
		return
	}
	for iteration := range iterations {
		// Position corrections can introduce a contact that was absent from the
		// initial broadphase (for example, a dense stack pushing into a wall).
		// Rebuild a bounded number of times so those constraints join this step.
		if iteration != 0 {
			world.buildContacts()
		}
		corrected := false
		for index := len(world.contacts) - 1; index >= 0; index-- {
			contact := &world.contacts[index]
			if !contact.sensor && world.contactAwake(contact) {
				corrected = world.solvePosition(contact) || corrected
			}
		}
		if !corrected {
			return
		}
	}
	// Finish with immovable constraints so a dense dynamic stack cannot leave
	// its last correction on the far side of a wall until the next tick.
	world.buildContacts()
	for index := len(world.contacts) - 1; index >= 0; index-- {
		contact := &world.contacts[index]
		if contact.sensor || !world.contactAwake(contact) {
			continue
		}
		bodyA := &world.bodies[world.colliders[contact.pair.a].bodyIndex]
		bodyB := &world.bodies[world.colliders[contact.pair.b].bodyIndex]
		if bodyA.bodyType != BodyDynamic || bodyB.bodyType != BodyDynamic {
			world.solvePosition(contact)
		}
	}
}

func (world *World) solveVelocities(delta float64, warmStart bool) {
	if !world.hasSolids {
		world.velocityContacts = world.velocityContacts[:0]
		return
	}
	gravity := 2 * world.Gravity.Length() * delta
	awake := false
	for index := range world.contacts {
		contact := &world.contacts[index]
		if contact.sensor {
			continue
		}
		// Geometry can survive multiple steps. Only restore impulses from
		// the preceding velocity pass, and always use current materials.
		ca, cb := &world.colliders[contact.pair.a], &world.colliders[contact.pair.b]
		a, b := &world.bodies[ca.bodyIndex], &world.bodies[cb.bodyIndex]
		if !world.contactAwake(contact) {
			for i := range contact.pointCount {
				p := &contact.points[i]
				p.normalImpulse, p.tangentImpulse, p.bounceVelocity = 0, 0, 0
			}
			continue
		}
		awake = true
		contact.friction = math.Sqrt(ca.friction * cb.friction)
		restitution := max(ca.restitution, cb.restitution)
		threshold := max(1, gravity*max(math.Abs(a.gravityScale), math.Abs(b.gravityScale)))
		for pointIndex := range contact.pointCount {
			point := &contact.points[pointIndex]
			point.normalImpulse, point.tangentImpulse, point.bounceVelocity = 0, 0, 0
			if restitution != 0 {
				speed := b.velocityAt(point.position.Sub(b.position)).Sub(a.velocityAt(point.position.Sub(a.position))).Dot(contact.normal)
				if speed < -threshold {
					point.bounceVelocity = -restitution * speed
				}
			}
		}
	}
	if !awake {
		world.velocityContacts = world.velocityContacts[:0]
		return
	}
	world.restoreContactImpulses(delta, warmStart)
	for range max(world.Iterations, 1) {
		for index := range world.contacts {
			contact := &world.contacts[index]
			if contact.sensor || !world.contactAwake(contact) {
				continue
			}
			world.solveVelocity(contact)
		}
	}
	world.velocityContacts = append(world.velocityContacts[:0], world.contacts...)
	world.contactDelta = delta
}

func (world *World) restoreContactImpulses(delta float64, warmStart bool) {
	previousIndex := 0
	for index := range world.contacts {
		contact := &world.contacts[index]
		key := pairKey(contact.pair.a, contact.pair.b)
		for previousIndex < len(world.velocityContacts) && pairKey(world.velocityContacts[previousIndex].pair.a, world.velocityContacts[previousIndex].pair.b) < key {
			previousIndex++
		}
		if previousIndex == len(world.velocityContacts) {
			break
		}
		previous := &world.velocityContacts[previousIndex]
		if contact.sensor || !world.contactAwake(contact) || previous.sensor || contact.pair != previous.pair || contact.generations != previous.generations ||
			contact.pointCount != previous.pointCount || contact.normal.Dot(previous.normal) < .99 {
			continue
		}
		bodyA := &world.bodies[world.colliders[contact.pair.a].bodyIndex]
		bodyB := &world.bodies[world.colliders[contact.pair.b].bodyIndex]
		scale := 1.0
		if warmStart && world.contactDelta > 0 {
			scale = delta / world.contactDelta
		}
		reverse := contact.pointCount == 2 && contact.points[0].position.Sub(previous.points[1].position).LengthSquared() < contact.points[0].position.Sub(previous.points[0].position).LengthSquared()
		for pointIndex := range contact.pointCount {
			oldIndex := pointIndex
			if reverse {
				oldIndex = 1 - pointIndex
			}
			point, old := &contact.points[pointIndex], &previous.points[oldIndex]
			point.normalImpulse, point.tangentImpulse = scale*old.normalImpulse, scale*old.tangentImpulse
			if warmStart {
				impulse := contact.normal.Mul(point.normalImpulse).Add(contact.normal.Perpendicular().Mul(point.tangentImpulse))
				world.applyPairImpulse(bodyA, bodyB, point.position.Sub(bodyA.position), point.position.Sub(bodyB.position), impulse)
			} else {
				point.bounceVelocity = max(point.bounceVelocity, old.bounceVelocity)
			}
		}
	}
}

func (world *World) solveVelocity(contact *manifold) {
	bodyA := &world.bodies[world.colliders[contact.pair.a].bodyIndex]
	bodyB := &world.bodies[world.colliders[contact.pair.b].bodyIndex]
	tangent := contact.normal.Perpendicular()
	for index := range contact.pointCount {
		point := &contact.points[index]
		ra, rb := point.position.Sub(bodyA.position), point.position.Sub(bodyB.position)
		mass := contactInverseMass(bodyA, bodyB, ra, rb, tangent)
		if mass <= 1e-12 {
			continue
		}
		speed := bodyB.velocityAt(rb).Sub(bodyA.velocityAt(ra)).Dot(tangent)
		limit := contact.friction * point.normalImpulse
		impulse := clamp(point.tangentImpulse-speed/mass, -limit, limit)
		world.applyPairImpulse(bodyA, bodyB, ra, rb, tangent.Mul(impulse-point.tangentImpulse))
		point.tangentImpulse = impulse
	}
	// Finish with support constraints so friction cannot leave residual rocking.
	if contact.pointCount == 2 && world.solveNormalPair(bodyA, bodyB, contact) {
		return
	}
	for index := range contact.pointCount {
		point := &contact.points[index]
		ra, rb := point.position.Sub(bodyA.position), point.position.Sub(bodyB.position)
		mass := contactInverseMass(bodyA, bodyB, ra, rb, contact.normal)
		if mass > 1e-12 {
			speed := bodyB.velocityAt(rb).Sub(bodyA.velocityAt(ra)).Dot(contact.normal)
			impulse := max(point.normalImpulse+(point.bounceVelocity-speed)/mass, 0)
			world.applyPairImpulse(bodyA, bodyB, ra, rb, contact.normal.Mul(impulse-point.normalImpulse))
			point.normalImpulse = impulse
		}
	}
}

func contactInverseMass(a, b *bodyState, ra, rb, axis Vector) float64 {
	ca, cb := cross(ra, axis), cross(rb, axis)
	return a.inverseMass + b.inverseMass + ca*ca*a.inverseInertia + cb*cb*b.inverseInertia
}

// Solve both normal constraints together so a face supports the body without
// alternately applying torque at its two ends. Impulses may push, never pull.
func (world *World) solveNormalPair(a, b *bodyState, contact *manifold) bool {
	p, q := &contact.points[0], &contact.points[1]
	ra, rb := p.position.Sub(a.position), p.position.Sub(b.position)
	sa, sb := q.position.Sub(a.position), q.position.Sub(b.position)
	n := contact.normal
	k11 := contactInverseMass(a, b, ra, rb, n)
	k22 := contactInverseMass(a, b, sa, sb, n)
	k12 := a.inverseMass + b.inverseMass + cross(ra, n)*cross(sa, n)*a.inverseInertia + cross(rb, n)*cross(sb, n)*b.inverseInertia
	b1 := p.bounceVelocity - b.velocityAt(rb).Sub(a.velocityAt(ra)).Dot(n) + k11*p.normalImpulse + k12*q.normalImpulse
	b2 := q.bounceVelocity - b.velocityAt(sb).Sub(a.velocityAt(sa)).Dot(n) + k12*p.normalImpulse + k22*q.normalImpulse
	impulses, ok := solveContactPair(k11, k12, k22, b1, b2)
	if !ok {
		return false
	}
	world.applyPairImpulse(a, b, ra, rb, n.Mul(impulses.X-p.normalImpulse))
	world.applyPairImpulse(a, b, sa, sb, n.Mul(impulses.Y-q.normalImpulse))
	p.normalImpulse, q.normalImpulse = impulses.X, impulses.Y
	return true
}

func solveContactPair(k11, k12, k22, b1, b2 float64) (Vector, bool) {
	determinant := k11*k22 - k12*k12
	if determinant <= 1e-6*k11*k22 || k11 <= 1e-12 || k22 <= 1e-12 {
		return Vector{}, false
	}
	x, y := (k22*b1-k12*b2)/determinant, (k11*b2-k12*b1)/determinant
	switch {
	case x >= 0 && y >= 0:
	case b2 >= 0 && k12*(b2/k22) >= b1:
		x, y = 0, b2/k22
	case b1 >= 0 && k12*(b1/k11) >= b2:
		x, y = b1/k11, 0
	case b1 <= 0 && b2 <= 0:
		x, y = 0, 0
	default:
		return Vector{}, false
	}
	return V(x, y), true
}

func (world *World) applyPairImpulse(bodyA, bodyB *bodyState, ra, rb, impulse Vector) {
	world.setMotion(bodyA, bodyA.velocity.Sub(impulse.Mul(bodyA.inverseMass)), bodyA.angularVelocity-cross(ra, impulse)*bodyA.inverseInertia)
	world.setMotion(bodyB, bodyB.velocity.Add(impulse.Mul(bodyB.inverseMass)), bodyB.angularVelocity+cross(rb, impulse)*bodyB.inverseInertia)
}

func (body *bodyState) velocityAt(offset Vector) Vector {
	if body.bodyType == BodyStatic {
		return Vector{}
	}
	angularVelocity := body.angularVelocity
	if body.fixedRotation {
		angularVelocity = 0
	}
	return body.velocity.Add(crossScalarVector(angularVelocity, offset))
}

func (world *World) solvePosition(contact *manifold) bool {
	colliderA := &world.colliders[contact.pair.a]
	colliderB := &world.colliders[contact.pair.b]
	bodyA := &world.bodies[colliderA.bodyIndex]
	bodyB := &world.bodies[colliderB.bodyIndex]
	// Only earlier corrections in this sweep can change the contact geometry.
	current := contact
	if world.proxies[contact.pair.a].boundsDirty || world.proxies[contact.pair.b].boundsDirty {
		updated, ok := collideShapes(contact.pair, *colliderA, *bodyA, *colliderB, *bodyB)
		if !ok {
			return false
		}
		current = &updated
	}
	slop := max(world.CollisionSlop, 0)
	depth := current.penetration - slop
	if depth <= 1e-9 {
		return false
	}
	var ra, rb [2]Vector
	var mass [2]float64
	for index := range current.pointCount {
		ra[index] = current.points[index].position.Sub(bodyA.position)
		rb[index] = current.points[index].position.Sub(bodyB.position)
		mass[index] = contactInverseMass(bodyA, bodyB, ra[index], rb[index], current.normal)
	}
	var impulses Vector
	var ok bool
	if current.pointCount == 2 {
		n := current.normal
		coupling := bodyA.inverseMass + bodyB.inverseMass + cross(ra[0], n)*cross(ra[1], n)*bodyA.inverseInertia + cross(rb[0], n)*cross(rb[1], n)*bodyB.inverseInertia
		impulses, ok = solveContactPair(mass[0], coupling, mass[1], current.points[0].penetration-slop+1e-6, current.points[1].penetration-slop+1e-6)
	}
	if !ok {
		index := 0
		if current.pointCount == 2 && current.points[1].penetration > current.points[0].penetration {
			index = 1
		}
		if mass[index] <= 1e-12 {
			return false
		}
		if index == 0 {
			impulses.X = (depth + 1e-6) / mass[index]
		} else {
			impulses.Y = (depth + 1e-6) / mass[index]
		}
	}
	correction := current.normal.Mul(impulses.X + impulses.Y)
	angleA := (cross(ra[0], current.normal)*impulses.X + cross(ra[1], current.normal)*impulses.Y) * bodyA.inverseInertia
	angleB := (cross(rb[0], current.normal)*impulses.X + cross(rb[1], current.normal)*impulses.Y) * bodyB.inverseInertia
	// Limit angular corrections while the linearized contact geometry is valid.
	scale := 1.0
	if angle := max(math.Abs(angleA), math.Abs(angleB)); angle > .2 {
		scale = .2 / angle
	}
	world.setPose(bodyA, bodyA.position.Sub(correction.Mul(scale*bodyA.inverseMass)), bodyA.rotation-scale*angleA)
	world.setPose(bodyB, bodyB.position.Add(correction.Mul(scale*bodyB.inverseMass)), bodyB.rotation+scale*angleB)
	return true
}

func (world *World) buildEvents() {
	// Both lists follow the broadphase's sorted slot order. A slot reused
	// with a new generation ends its old contact before starting the new one.
	events, previous := world.events[:0], world.active
	for index := range world.contacts {
		contact := &world.contacts[index]
		ca, cb := &world.colliders[contact.pair.a], &world.colliders[contact.pair.b]
		a, b := &world.bodies[ca.bodyIndex], &world.bodies[cb.bodyIndex]
		idA := makeColliderID(uint32(contact.pair.a), ca.generation)
		idB := makeColliderID(uint32(contact.pair.b), cb.generation)
		key := eventKey(idA, idB)
		phase := CollisionBegin
		for len(previous) != 0 {
			old := &previous[0]
			if eventKey(old.ColliderA, old.ColliderB) > key {
				break
			}
			previous = previous[1:]
			if old.ColliderA == idA && old.ColliderB == idB {
				phase = CollisionStay
				break
			}
			old.Phase = CollisionEnd
			events = append(events, *old)
		}
		events = append(events, CollisionEvent{
			Phase: phase, ColliderA: idA, ColliderB: idB,
			BodyA: makeBodyID(ca.bodyIndex, a.generation), BodyB: makeBodyID(cb.bodyIndex, b.generation),
			UserDataA: a.userData, UserDataB: b.userData,
			CollisionTypeA: ca.collisionType, CollisionTypeB: cb.collisionType,
			Normal: contact.normal, Point: contact.point, Penetration: contact.penetration,
		})
	}
	for i := range previous {
		previous[i].Phase = CollisionEnd
		events = append(events, previous[i])
	}
	world.events = events
	world.active = world.active[:0]
	if len(events) == len(world.contacts) {
		world.active = append(world.active, events...)
		return
	}
	for i := range events {
		if events[i].Phase != CollisionEnd {
			world.active = append(world.active, events[i])
		}
	}
}

func (world *World) bodyState(id BodyID) *bodyState {
	_, state := world.resolveBody(id)
	return state
}

func (world *World) resolveBody(id BodyID) (uint32, *bodyState) {
	index, generation := splitID(uint64(id))
	if uint(index) >= uint(len(world.bodies)) {
		return 0, nil
	}
	state := &world.bodies[index]
	if !state.alive || state.generation != generation {
		return 0, nil
	}
	return index, state
}

func (world *World) colliderState(id ColliderID) *colliderState {
	_, state := world.resolveCollider(id)
	return state
}

func (world *World) resolveCollider(id ColliderID) (uint32, *colliderState) {
	index, generation := splitID(uint64(id))
	if uint(index) >= uint(len(world.colliders)) {
		return 0, nil
	}
	state := &world.colliders[index]
	if !state.alive || state.generation != generation {
		return 0, nil
	}
	return index, state
}

func makeBodyID(index, generation uint32) BodyID {
	return BodyID(uint64(generation)<<32 | uint64(index+1))
}

func makeColliderID(index, generation uint32) ColliderID {
	return ColliderID(uint64(generation)<<32 | uint64(index+1))
}

func splitID(value uint64) (uint32, uint32) {
	low := uint32(value)
	if low == 0 {
		return math.MaxUint32, 0
	}
	return low - 1, uint32(value >> 32)
}

// The low halves of collider IDs hold one-based slot indices.
func eventKey[T ColliderID | ColliderID3D](a, b T) uint64 {
	return uint64(a)<<32 | uint64(uint32(b))
}

func pairKey(a, b int) uint64 {
	if a > b {
		a, b = b, a
	}
	return uint64(uint32(a))<<32 | uint64(uint32(b))
}

func (state *colliderState) setColliderShape[S Shape2D](shape S) bool {
	kind, a, b, radius, rotation := state.kind, state.a, state.b, state.radius, state.rotation
	switch value := any(shape).(type) {
	case Circle:
		state.kind, state.a, state.radius = shapeCircle, value.Center, max(value.Radius, 0)
		state.b, state.rotation = Vector{}, 0
	case Box:
		state.kind, state.a = shapeBox, value.Center
		state.b = Vector{X: max(value.HalfExtents.X, 0), Y: max(value.HalfExtents.Y, 0)}
		state.radius, state.rotation = 0, value.Rotation
	case Segment:
		state.kind, state.a, state.b = shapeSegment, value.Start, value.End
		state.radius, state.rotation = max(value.Radius, 0), 0
	default:
		panic("physics: unsupported collider shape")
	}
	return kind != state.kind || a != state.a || b != state.b || radius != state.radius || rotation != state.rotation
}

func (state colliderState) shapeFromState[S Shape2D]() S {
	var value any
	switch state.kind {
	case shapeCircle:
		value = Circle{Center: state.a, Radius: state.radius}
	case shapeBox:
		value = Box{Center: state.a, HalfExtents: state.b, Rotation: state.rotation}
	case shapeSegment:
		value = Segment{Start: state.a, End: state.b, Radius: state.radius}
	}
	return value.(S)
}

func shapeInertia(shape colliderState, mass float64) float64 {
	switch shape.kind {
	case shapeCircle:
		return mass * (shape.radius*shape.radius*.5 + shape.a.LengthSquared())
	case shapeBox:
		width, height := shape.b.X*2, shape.b.Y*2
		return mass * ((width*width+height*height)/12 + shape.a.LengthSquared())
	case shapeSegment:
		lengthSquared := shape.b.Sub(shape.a).LengthSquared()
		center := shape.a.Add(shape.b).Mul(.5)
		return mass * (lengthSquared/12 + center.LengthSquared())
	default:
		return math.Inf(1)
	}
}

func (world *World) setMotion(body *bodyState, velocity Vector, angular float64) {
	if body.managed && (velocity != body.velocity || angular != body.angularVelocity) {
		world.writes.record(body.userData, false)
	}
	body.velocity, body.angularVelocity = velocity, angular
}
