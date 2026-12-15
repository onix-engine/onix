//go:build !onix_release

package graphics

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// PreprocessAtlas compiles TexturePacker JSON when data is atlas metadata.
func PreprocessAtlas(data []byte) (compiled []byte, atlas bool, err error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false, nil
	}
	var source atlasSource
	if err := json.Unmarshal(trimmed, &source); err != nil || source.Frames == nil || source.Meta == nil {
		return nil, false, nil
	}
	metadata, err := source.metadata()
	if err != nil {
		return nil, true, err
	}
	compiled, err = MarshalAtlas(metadata)
	return compiled, true, err
}

type atlasSource struct {
	Frames json.RawMessage `json:"frames"`
	Meta   json.RawMessage `json:"meta"`
}

func parseAtlasSource(data []byte) (*AtlasMetadata, error) {
	var source atlasSource
	if err := json.Unmarshal(data, &source); err != nil {
		return nil, fmt.Errorf("decode atlas metadata: %w", err)
	}
	return source.metadata()
}

func (s atlasSource) metadata() (*AtlasMetadata, error) {
	var metadata AtlasMetadata
	if s.Meta != nil {
		if err := json.Unmarshal(s.Meta, &metadata.Meta); err != nil {
			return nil, fmt.Errorf("decode atlas metadata: %w", err)
		}
	}
	frames, err := parseAtlasFrames(s.Frames)
	if err != nil {
		return nil, err
	}
	metadata.Frames = frames
	return &metadata, nil
}

func parseAtlasFrames(data []byte) ([]AtlasFrame, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("decode atlas frames: %w", err)
	}

	var frames []AtlasFrame
	switch token {
	case json.Delim('['):
		for decoder.More() {
			var frame AtlasFrame
			if err := decoder.Decode(&frame); err != nil {
				return nil, fmt.Errorf("decode atlas frame: %w", err)
			}
			frames = append(frames, frame)
		}
	case json.Delim('{'):
		for decoder.More() {
			name, err := decoder.Token()
			if err != nil {
				return nil, fmt.Errorf("decode atlas frame name: %w", err)
			}
			filename, ok := name.(string)
			if !ok {
				return nil, fmt.Errorf("atlas frame name must be a string")
			}
			var frame AtlasFrame
			if err := decoder.Decode(&frame); err != nil {
				return nil, fmt.Errorf("decode atlas frame %q: %w", filename, err)
			}
			if frame.Filename == "" {
				frame.Filename = filename
			}
			frames = append(frames, frame)
		}
	default:
		return nil, fmt.Errorf("atlas frames must be an array or object")
	}
	return frames, nil
}
