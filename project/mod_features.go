package project

// NamedResourceKinds identifies the module registrations retained by a build.
type NamedResourceKinds uint8

const (
	NamedFont NamedResourceKinds = 1 << iota
	NamedVideo
	NamedHTML
	NamedAudio
	AllNamedResources = NamedFont | NamedVideo | NamedHTML | NamedAudio
)

// ModAssetInputs records each validated source once in declaration order.
type ModAssetInputs struct {
	Models  []ModelSpec
	Rigs    []Rigby2DSpec
	Shaders []int
}

// PackageInputs holds the reachable definitions and asset inputs for one target.
// Shader compilation replaces private element slices before serialization.
type PackageInputs struct {
	*CompiledProject
	Assets           map[ModID]ModAssetInputs
	HasShaderSources bool
}
