//go:build goexperiment.jsonv2

package project

import "encoding/json/jsontext"

// json.RawMessage aliases Value in this toolchain. Use its defining package
// so the plan keeps its typedbin fingerprint without importing the JSON codec.
type rawSlotValue = jsontext.Value
