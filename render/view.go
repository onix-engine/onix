package render

type RenderViewMode uint8

const (
	RenderViewLit RenderViewMode = iota
	RenderViewUnlit
	RenderViewWireframe
	RenderViewPicking
)

// RenderView binds typed camera data to an optional output target. The camera
// payload remains owned by the caller, so render does not depend on ECS types.
type RenderView[T any] struct {
	Camera   T
	Target   *RenderTarget
	Viewport Rect
	Clear    RenderTargetClear
	Mode     RenderViewMode
}

func NewRenderView[T any](camera T) RenderView[T] {
	return RenderView[T]{
		Camera: camera,
		Clear:  RenderTargetClear{ClearColor: true, ClearDepth: true},
		Mode:   RenderViewLit,
	}
}
