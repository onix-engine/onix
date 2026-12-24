// Package rigby2d loads Rigby2D skeleton exports, evaluates animation tracks
// and constraints, and builds indexed meshes for Onix.
package rigby2d

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/internal/sourcejson"
)

// The two decoders share a typed description of the export. Compilation resolves
// names, defaults and sparse data once, before any player sees the resource.
type skeletonFile struct {
	Skeleton                                  *header
	Animations                                map[string]*animationFile
	Events                                    map[string]eventFile
	Bones                                     []boneFile
	Slots                                     []slotFile
	Skins                                     []skinFile
	Constraints, IK, Transform, Path, Physics []constraintFile
}

type header struct {
	Version       string `json:"spine"`
	Width, Height float64
}

type boneFile struct {
	ScaleX, ScaleY                         *float64
	Name, Parent, Inherit, Transform       string
	X, Y, Rotation, ShearX, ShearY, Length float64
	Skin                                   bool
}

type slotFile struct{ Name, Bone, Attachment, Color, Dark, Blend string }

type skinFile struct {
	Attachments                                              map[string]map[string]*attachmentFile
	Name                                                     string
	Bones, Constraints, IK, Transform, Path, Physics, Slider []string
}

type sequenceFile struct {
	Start                *int
	Count, Digits, Setup int
}

type attachmentFile struct {
	Sequence                                           *sequenceFile
	ScaleX, ScaleY                                     *float64
	Deform, Timelines, ConstantSpeed                   *bool
	Type, Name, Path, Color, Parent, Source, Skin, End string
	Vertices, UVs, Lengths                             []float64
	Triangles                                          []uint32
	VertexCount                                        int
	X, Y, Rotation, Width, Height                      float64
	Inverse, Closed                                    bool
}

type eventFile struct {
	Int                    *int
	Float, Volume, Balance *float64
	String                 *string
	Name, Audio            string
	Time                   float64
}

type channels = map[string][]keyFile
type animationFile struct {
	Bones, Slots, Path, Physics, Slider map[string]channels
	IK, Transform                       channels
	Attachments                         map[string]map[string]map[string]channels
	Deform                              map[string]map[string]channels
	DrawOrder                           []orderFile
	Events                              []eventFile
}

type orderFile struct {
	Offsets []slotOffset
	Time    float64
}
type slotOffset struct {
	Slot   string
	Offset int
}

// ConstraintMix stores the per-axis influences of a constraint timeline.
type ConstraintMix struct {
	MixRotate, MixX, MixY, MixScaleX, MixScaleY, MixShearY *float64
	RotateMix, TranslateMix, ScaleMix, ShearMix            *float64
}

func (m ConstraintMix) values() values {
	x := fallback(m.MixX, fallback(m.TranslateMix, 1))
	s := fallback(m.MixScaleX, fallback(m.ScaleMix, 1))
	return values{fallback(m.MixRotate, fallback(m.RotateMix, 1)), x, fallback(m.MixY, x), s, fallback(m.MixScaleY, s), fallback(m.MixShearY, fallback(m.ShearMix, 1))}
}

type keyFile struct {
	ConstraintMix
	X, Y, Angle, Mix, Position, Spacing, Delay, C3, C4 *float64
	BendPositive                                       *bool
	Name, Color, Light, Dark, Inherit, Mode            string
	Value                                              scalar
	Vertices                                           []float64
	Curve                                              curveFile
	Time, Softness, C2                                 float64
	Offset, Index                                      int
	Compress, Stretch                                  bool
}

// Some format fields can represent a numeric value or an enum.
type scalar struct {
	Number *float64
	Text   string
}

func (s *scalar) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		return sourcejson.Unmarshal(data, &s.Text)
	}
	return sourcejson.Unmarshal(data, &s.Number)
}

type curveFile struct {
	Points              []float64
	Stepped, Normalized bool
}

func (c *curveFile) UnmarshalJSON(data []byte) error {
	switch data[0] {
	case '"':
		c.Stepped = string(data) == "\"stepped\""
	case '[':
		if err := sourcejson.Unmarshal(data, &c.Points); err != nil {
			return err
		}
		if len(c.Points)%4 != 0 {
			return fmt.Errorf("incomplete bezier control points")
		}
	case 'n':
	default:
		v, err := strconv.ParseFloat(string(data), 64)
		if err != nil {
			return err
		}
		c.Points = []float64{v}
		c.Normalized = true
	}
	return nil
}

type propertyFile struct {
	To     map[string]mappingFile
	Offset float64
}
type mappingFile struct {
	Max, Scale *float64
	Offset     float64
}

type constraintFile struct {
	ConstraintMix
	Properties                                                                                     map[string]propertyFile
	Order                                                                                          *int
	BendPositive, LocalSource, LocalTarget                                                         *bool
	Scale, Mix, Inertia, Strength, Damping, Mass, Limit, FPS                                       *float64
	ScaleY                                                                                         scalar
	Name, Type, Target, Source, Slot, Bone, Property, Animation                                    string
	PositionMode, SpacingMode, RotateMode                                                          string
	Bones                                                                                          []string
	X, Y, Rotation, Rotate, ScaleX, ShearX, ShearY                                                 float64
	Position, Spacing, Softness, Wind, Gravity, Time, Offset                                       float64
	Skin, Compress, Stretch, Uniform, Local, Relative, Additive, Clamp, Loop                       bool
	InertiaGlobal, StrengthGlobal, DampingGlobal, MassGlobal, WindGlobal, GravityGlobal, MixGlobal bool
}

func fallback[T float64 | int | bool | string](v *T, d T) T {
	if v != nil {
		return *v
	}
	return d
}

func decodeSkeleton(data []byte) (*skeletonFile, error) {
	var f skeletonFile
	if len(data) > 11 && data[8] >= 4 && data[8] < 64 && (string(data[9:12]) == "4.3" || string(data[9:12]) == "4.2") {
		if err := readBinary(data, &f); err != nil {
			return nil, err
		}
	} else {
		data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
		if len(data) == 0 || data[0] != '{' {
			return nil, fmt.Errorf("rigby2d: expected skeleton JSON or .skel 4.2/4.3")
		}
		if err := sourcejson.Unmarshal(data, &f); err != nil {
			return nil, fmt.Errorf("rigby2d: skeleton JSON: %w", err)
		}
	}
	if f.Skeleton == nil || len(f.Bones) == 0 {
		return nil, fmt.Errorf("rigby2d: missing skeleton header or bones")
	}
	if v := f.Skeleton.Version; v != "" && !strings.HasPrefix(v, "4.") && !strings.HasPrefix(v, "3.8") {
		return nil, fmt.Errorf("rigby2d: unsupported skeleton version %q", v)
	}
	return &f, nil
}
