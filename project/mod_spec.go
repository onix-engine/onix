package project

import (
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	engineui "github.com/onix-engine/onix/ui"
)

const (
	DefaultSceneFile = "main.json"
	SceneDirectory   = "resources/scenes"
	ModFileName      = "mod.json"
	// CoordinateSpaceNone declares a behavior or data module without ECS content.
	CoordinateSpaceNone CoordinateSpace = "none"
)

type ModID string
type ValueType string

const (
	StringValue ValueType = "string"
	BoolValue   ValueType = "bool"
	NumberValue ValueType = "number"
	IntValue    ValueType = "int"
	ColorValue  ValueType = "color"
	Vec2Value   ValueType = "vec2"
	Vec3Value   ValueType = "vec3"
	VisualValue ValueType = "visual"
)

// ProjectSpec selects the entry and scene order. Scene files live in
// resources/scenes; compilation discovers additional scenes in that directory.
type ProjectSpec struct {
	Launch     *LaunchConfig             `json:"launch,omitempty"`
	Types      map[ValueType]ValueSchema `json:"types,omitempty"`
	Entry      SceneID                   `json:"entry"`
	ClearColor string                    `json:"clearColor,omitempty"`
	Engine     EngineConfig              `json:"engine,omitempty"`
	Scenes     []SceneID                 `json:"scenes,omitempty"`
	Viewport   SizeConfig                `json:"viewport,omitempty"`
	Window     WindowConfig              `json:"window,omitempty"`
}

type ValueSchema struct {
	Fields map[string]ValueType `json:"fields"`
}

// SceneExitPolicy controls the departing scene's lifetime. The default is destruction.
type SceneExitPolicy uint8

const (
	SceneExitDestroy SceneExitPolicy = iota
	SceneExitRetain
)

func (p SceneExitPolicy) String() string {
	switch p {
	case SceneExitDestroy:
		return "destroy"
	case SceneExitRetain:
		return "retain"
	}
	return ""
}

type ModComponents struct {
	RigidBody3D            *RigidBody3DSpec            `json:"rigidBody3D,omitempty"`
	AmbientLight           *AmbientLightSpec           `json:"ambientLight,omitempty"`
	Anchor                 *scene.Anchor               `json:"anchor,omitempty"`
	Sprite                 *ModSpriteSpec              `json:"sprite,omitempty"`
	Trail                  *SpriteTrailSpec            `json:"trail,omitempty"`
	Material               *ModMaterial2DSpec          `json:"material,omitempty"`
	Shader                 *ShaderComponentSpec        `json:"shader,omitempty"`
	Input                  *ModInputSpec               `json:"input,omitempty"`
	SegmentCollider2D      *SegmentCollider2DSpec      `json:"segmentCollider2D,omitempty"`
	Animation              *AnimationComponentSpec     `json:"animation,omitempty"`
	HTML                   *ModHTMLSpec                `json:"html,omitempty"`
	Emitter                *EmitterSpec                `json:"emitter,omitempty"`
	Particle               *TextureSpec                `json:"particle,omitempty"`
	Tilemap                *TilemapSpec                `json:"tilemap,omitempty"`
	Layout                 *LayoutSpec                 `json:"layout,omitempty"`
	TriangleMeshCollider3D *TriangleMeshCollider3DSpec `json:"triangleMeshCollider3D,omitempty"`
	Text                   *TextComponentSpec          `json:"text,omitempty"`
	Rigby2D                *ModRigby2DSpec             `json:"rigby2d,omitempty"`
	ConvexHullCollider3D   *ConvexHullCollider3DSpec   `json:"convexHullCollider3D,omitempty"`
	CompoundCollider3D     *CompoundCollider3DSpec     `json:"compoundCollider3D,omitempty"`
	Camera                 *Camera3DSpec               `json:"camera,omitempty"`
	Camera2D               *ModCamera2DSpec            `json:"camera2D,omitempty"`
	Model                  *ModelSpec                  `json:"model,omitempty"`
	DirectionalLight       *DirectionalLightSpec       `json:"directionalLight,omitempty"`
	PointLight             *PointLightSpec             `json:"pointLight,omitempty"`
	SpotLight              *SpotLightSpec              `json:"spotLight,omitempty"`
	AreaLight              *AreaLightSpec              `json:"areaLight,omitempty"`
	RigidBody2D            *RigidBody2DSpec            `json:"rigidBody2D,omitempty"`
	Collision              *ModCollisionSpec           `json:"collision,omitempty"`
	CircleCollider2D       *CircleCollider2DSpec       `json:"circleCollider2D,omitempty"`
	BoxCollider2D          *BoxCollider2DSpec          `json:"boxCollider2D,omitempty"`
	Size                   []float32                   `json:"size,omitempty"`
}

type LayoutSpec struct {
	ConstraintNum       int                                `json:"constraintNum,omitempty"`
	Padding             scene.UIRect                       `json:"padding,omitzero"`
	CellSize            mgl32.Vec2                         `json:"cellSize,omitzero"`
	SpacingY            float32                            `json:"spacingY,omitempty"`
	SpacingX            float32                            `json:"spacingX,omitempty"`
	VerticalDirection   engineui.LayoutVerticalDirection   `json:"verticalDirection,omitempty"`
	HorizontalDirection engineui.LayoutHorizontalDirection `json:"horizontalDirection,omitempty"`
	Type                engineui.LayoutType                `json:"type,omitempty"`
	StartAxis           engineui.LayoutStartAxis           `json:"startAxis,omitempty"`
	AffectedByScale     bool                               `json:"affectedByScale,omitempty"`
	AutoAlignment       bool                               `json:"autoAlignment,omitempty"`
	Constraint          engineui.LayoutConstraint          `json:"constraint,omitempty"`
	ResizeMode          engineui.LayoutResizeMode          `json:"resizeMode,omitempty"`
}

type ModHTMLSpec struct {
	Resource    string `json:"resource"`
	Font        string `json:"font,omitempty"`
	BoldFont    string `json:"boldFont,omitempty"`
	PassThrough bool   `json:"passThrough,omitempty"`
}

// Collision publishes solver results without exposing either module's ECS IDs.
type ModCollisionSpec struct {
	Emit string `json:"emit"`
}

type ModCamera2DSpec struct {
	Clear      *bool                `json:"clear,omitempty"`
	ClearColor string               `json:"clearColor,omitempty"`
	Order      int                  `json:"order,omitempty"`
	Viewport   scene.CameraViewport `json:"viewport,omitzero"`
	Scale      float32              `json:"scale,omitempty"`
}

type ModRigby2DSpec struct {
	Source    Rigby2DSpec `json:"source"`
	Animation string      `json:"animation,omitempty"`
	Skin      string      `json:"skin,omitempty"`
	Loop      bool        `json:"loop,omitempty"`
	Speed     float32     `json:"speed,omitempty"`
}

type ModSpriteSpec struct {
	Texture *TextureSpec `json:"texture,omitempty"`
	Alpha   *float32     `json:"alpha,omitempty"`
}

type ModMaterial2DSpec struct {
	Custom [4][4]float32 `json:"custom,omitzero"`
}

type ModInputSpec struct {
	Pointer  bool `json:"pointer,omitempty"`
	Keyboard bool `json:"keyboard,omitempty"`
	Text     bool `json:"text,omitempty"`
	Files    bool `json:"files,omitempty"`
}

// CompiledProject stores resolved indices and typed values so dispatch and
// slot updates can run without decoding JSON.
type CompiledProject struct {
	Systems []RuntimeFeatureID
	Mods    []CompiledMod
	Scenes  []CompiledScene
	Spec    ProjectSpec
	Entry   uint32
}

type CompiledMod struct {
	Components ModComponents
	Behavior   string
	Space      CoordinateSpace
	ID         ModID
	Resources  []CompiledModResource
	Slots      []CompiledSlot
	Mounts     []CompiledSlotMount
	Elements   []CompiledModElement
	Transform  ModTransform
}

type CompiledModElement struct {
	ID         string
	Space      CoordinateSpace
	Components ModComponents
	Transform  ModTransform
	Parent     int32
	Visible    bool
}

// CompiledModResource.Path is relative to its module, just like inline component paths.
type CompiledModResource struct {
	Name string
	Kind ResourceID
	Path string
}

type ModTransform struct {
	Position [3]float32
	Rotation [3]float32
	Scale    [3]float32
}

type CompiledSlot struct {
	Name     string
	Type     ValueType
	Default  SlotValue
	Writable bool
}

// CompiledSlotMount describes only visual slots, in ascending slot index order.
type CompiledSlotMount struct {
	Slot      uint32
	Placement ModTransform
}

type SlotValue struct {
	Type    ValueType
	String  string
	Fields  []SlotFieldValue
	Number  float64
	Integer int64
	Vector  [4]float32
	Bool    bool
}

type SlotFieldValue struct {
	Name  string
	Value SlotValue
}

type CompiledScene struct {
	ID          SceneID
	Behavior    string
	Instances   []CompiledModInstance
	Connections []CompiledConnection
	Transform   ModTransform
	ExitPolicy  SceneExitPolicy
}

// Connection indices address the flattened instance list. -1 is the scene.
// InputSource is the scene's synchronous engine input stream.
const InputSource = "$input"

type CompiledConnection struct {
	Output, Input  string
	Source, Target int32
}

type CompiledModInstance struct {
	ID              string
	Slots           []SlotValue
	Placement       ModTransform
	Mod             uint32
	Parent          int32 // Lifecycle parent, including modules without spatial content.
	PlacementParent int32 // Nearest spatial ancestor, or -1 for a scene root.
	Enabled         bool
	Visible         bool
}
