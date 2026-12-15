// Package strictjson decodes a single configuration value.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

func Decode[T any](data []byte, target *T) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("file is empty")
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return errors.New("null is not a valid configuration value")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func Read[T any](data []byte) (T, error) {
	var value T
	err := Decode(data, &value)
	return value, err
}
