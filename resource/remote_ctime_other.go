//go:build !linux && !darwin && !js

package resource

import "os"

func sameChangeTime(a, b os.FileInfo) bool { return true }
