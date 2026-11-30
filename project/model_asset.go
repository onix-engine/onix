package project

// ModelNode retains the source node index, hierarchy and initial transforms.
// Path is the unambiguous animation binding, including for duplicate names.
type ModelNode struct {
	Name   string
	Path   string
	Parent int32
	Local  [16]float32
	World  [16]float32
}
