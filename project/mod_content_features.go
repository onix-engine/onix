package project

type ModContentFeatures uint16

const (
	ModContentAnimations ModContentFeatures = 1 << iota
	ModContentLayout
	ModContentTrail
	ModContentHTML
	ModContentParticles
	ModContentTilemaps
	ModContentRigby2D
	ModContentRender3D
	ModContentPhysics2D
	ModContentPhysics3D
	ModContentSprite
	ModContentMaterial
	ModContentShader2D
	ModContentText
	ModContentCamera2D
	ModContent2D  = ModContentSprite | ModContentMaterial | ModContentShader2D | ModContentText | ModContentCamera2D
	ModContentAll = (ModContentCamera2D << 1) - 1
)

// A model may consist solely of an external collision shape.
func (c *ModComponents) hasRenderModel() bool {
	m := c.Model
	return m != nil && (m.CollisionPath == "" || m.Path != "" || m.Mesh != nil || m.AnimationPath != "" || c.Shader != nil)
}

func (c ModComponents) ContentFeatures() (features ModContentFeatures) {
	if c.Sprite != nil {
		features |= ModContentSprite
	}
	if c.Material != nil {
		features |= ModContentMaterial
	}
	if c.Shader != nil && c.Model == nil {
		features |= ModContentShader2D
	}
	if c.Text != nil {
		features |= ModContentText
	}
	if c.Camera2D != nil {
		features |= ModContentCamera2D
	}
	if c.Animation != nil {
		features |= ModContentAnimations
	}
	if c.Layout != nil {
		features |= ModContentLayout
	}
	if c.Trail != nil {
		features |= ModContentTrail
	}
	if c.HTML != nil {
		features |= ModContentHTML
	}
	if c.Emitter != nil || c.Particle != nil {
		features |= ModContentParticles
	}
	if c.Tilemap != nil {
		features |= ModContentTilemaps
	}
	if c.Rigby2D != nil {
		features |= ModContentRigby2D
	}
	if c.hasRenderModel() || c.Camera != nil || c.AmbientLight != nil || c.DirectionalLight != nil || c.PointLight != nil || c.SpotLight != nil || c.AreaLight != nil {
		features |= ModContentRender3D
	}
	if c.RigidBody3D != nil || c.TriangleMeshCollider3D != nil || c.ConvexHullCollider3D != nil || c.CompoundCollider3D != nil || c.Model != nil && (c.Model.Collision != "" || c.Model.CollisionPath != "") {
		features |= ModContentPhysics3D
	}
	if c.RigidBody2D != nil || c.CircleCollider2D != nil || c.BoxCollider2D != nil || c.SegmentCollider2D != nil || c.Collision != nil && c.RigidBody3D == nil {
		features |= ModContentPhysics2D
	}
	return
}
