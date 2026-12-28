package compiler

import (
	"encoding/json"

	"github.com/onix-engine/onix/project"
)

type SceneSpec struct {
	Behavior    string                  `json:"behavior,omitempty"`
	Modules     []ModInstanceSpec       `json:"modules"`
	Connections []ConnectionSpec        `json:"connections,omitempty"`
	Transform   ModTransformSpec        `json:"transform,omitzero"`
	ExitPolicy  project.SceneExitPolicy `json:"exitPolicy,omitempty"`
}

// Qualified names address an instance. Bare names address the scene behavior.
type ConnectionSpec struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type ModSpec struct {
	Components project.ModComponents      `json:"components,omitzero"`
	Resources  map[string]ModResourceSpec `json:"resources,omitempty"`
	Slots      map[string]SlotSpec        `json:"slots,omitempty"`
	Name       string                     `json:"name,omitempty"`
	Space      project.CoordinateSpace    `json:"space,omitempty"`
	Behavior   string                     `json:"behavior,omitempty"`
	Transform  ModTransformSpec           `json:"transform,omitzero"`
	Elements   []ModElementSpec           `json:"elements,omitempty"`
}

type ModInstanceSpec struct {
	Slots     map[string]json.RawMessage `json:"slots,omitempty"`
	Enabled   *bool                      `json:"enabled,omitempty"`
	Visible   *bool                      `json:"visible,omitempty"`
	ID        string                     `json:"id"`
	Mod       project.ModID              `json:"mod"`
	Placement ModTransformSpec           `json:"placement,omitzero"`
	Children  []ModInstanceSpec          `json:"children,omitempty"`
}

type SlotSpec struct {
	Placement *ModTransformSpec `json:"placement,omitempty"`
	Writable  *bool             `json:"writable,omitempty"`
	Type      project.ValueType `json:"type"`
	Default   json.RawMessage   `json:"default,omitempty"`
}

func (slot SlotSpec) MountTransform() ModTransformSpec {
	if slot.Placement == nil {
		return ModTransformSpec{}
	}
	return *slot.Placement
}

type ModTransformSpec struct {
	Position []float32 `json:"position,omitempty"`
	Rotation []float32 `json:"rotation,omitempty"`
	Scale    []float32 `json:"scale,omitempty"`
}

// Elements are private implementation details of one module. Scene messages and
// placements cannot address them; only the owning behavior can obtain a handle.
type ModElementSpec struct {
	Components project.ModComponents   `json:"components,omitzero"`
	Visible    *bool                   `json:"visible,omitempty"`
	ID         string                  `json:"id"`
	Parent     string                  `json:"parent,omitempty"`
	Space      project.CoordinateSpace `json:"space,omitempty"`
	Transform  ModTransformSpec        `json:"transform,omitzero"`
}

type ModResourceSpec struct {
	Kind project.ResourceID `json:"kind"`
	Path string             `json:"path"`
}
