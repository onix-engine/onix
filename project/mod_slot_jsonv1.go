//go:build !goexperiment.jsonv2

package project

import "encoding/json"

// With JSON v2 disabled the toolchain defines RawMessage in encoding/json.
type rawSlotValue = json.RawMessage
