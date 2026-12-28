//go:build !onix_release || !onix_no_project_source

package project

import (
	"encoding/json"
	"fmt"
)

func (p SceneExitPolicy) MarshalText() ([]byte, error) {
	if name := p.String(); name != "" {
		return []byte(name), nil
	}
	return nil, fmt.Errorf("invalid exitPolicy %d", p)
}

func (p *SceneExitPolicy) UnmarshalText(text []byte) error {
	switch string(text) {
	case "destroy":
		*p = SceneExitDestroy
	case "retain":
		*p = SceneExitRetain
	default:
		return fmt.Errorf("exitPolicy: expected destroy or retain, got %q", text)
	}
	return nil
}

type SceneSpec struct {
	Behavior    string            `json:"behavior,omitempty"`
	Modules     []ModInstanceSpec `json:"modules"`
	Connections []ConnectionSpec  `json:"connections,omitempty"`
	Transform   ModTransformSpec  `json:"transform,omitzero"`
	ExitPolicy  SceneExitPolicy   `json:"exitPolicy,omitempty"`
}

// Qualified names address an instance. Bare names address the scene behavior.
type ConnectionSpec struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type ModSpec struct {
	Components ModComponents              `json:"components,omitzero"`
	Resources  map[string]ModResourceSpec `json:"resources,omitempty"`
	Slots      map[string]SlotSpec        `json:"slots,omitempty"`
	Name       string                     `json:"name,omitempty"`
	Space      CoordinateSpace            `json:"space,omitempty"`
	Behavior   string                     `json:"behavior,omitempty"`
	Transform  ModTransformSpec           `json:"transform,omitzero"`
	Elements   []ModElementSpec           `json:"elements,omitempty"`
}

type ModInstanceSpec struct {
	Slots     map[string]json.RawMessage `json:"slots,omitempty"`
	Enabled   *bool                      `json:"enabled,omitempty"`
	Visible   *bool                      `json:"visible,omitempty"`
	ID        string                     `json:"id"`
	Mod       ModID                      `json:"mod"`
	Placement ModTransformSpec           `json:"placement,omitzero"`
	Children  []ModInstanceSpec          `json:"children,omitempty"`
}

type SlotSpec struct {
	Placement *ModTransformSpec `json:"placement,omitempty"`
	Writable  *bool             `json:"writable,omitempty"`
	Type      ValueType         `json:"type"`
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
	Components ModComponents    `json:"components,omitzero"`
	Visible    *bool            `json:"visible,omitempty"`
	ID         string           `json:"id"`
	Parent     string           `json:"parent,omitempty"`
	Space      CoordinateSpace  `json:"space,omitempty"`
	Transform  ModTransformSpec `json:"transform,omitzero"`
}

type ModResourceSpec struct {
	Kind ResourceID `json:"kind"`
	Path string     `json:"path"`
}
