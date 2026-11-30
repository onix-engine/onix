// Package rendertest provides render devices scoped to individual tests.
package rendertest

import (
	"testing"

	"github.com/onix-engine/onix/render"
)

func Activate(t testing.TB, driver render.Driver) *render.Device {
	t.Helper()
	device, err := render.NewDevice(driver)
	if err != nil {
		t.Fatal(err)
	}
	device.Activate()
	t.Cleanup(device.Destroy)
	return device
}
