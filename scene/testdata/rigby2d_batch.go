// Regenerate the shared batch and startup fixture with go generate ./scene.
package main

import (
	"github.com/onix-engine/onix/rigby2d"
	"os"
)

func main() {
	const base = "../testdata/resources/rigby2d/startup"
	skeleton, err := os.ReadFile(base + ".json")
	if err != nil {
		panic(err)
	}
	atlas, err := os.ReadFile(base + ".atlas")
	if err != nil {
		panic(err)
	}
	data, err := rigby2d.Preprocess(skeleton, atlas)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(base+".onix", data, 0644); err != nil {
		panic(err)
	}
}
