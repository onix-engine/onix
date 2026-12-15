// Regenerate the one-region batch fixture with go generate ./scene.
package main

import (
	"os"

	"github.com/onix-engine/onix/spine"
)

func main() {
	skeleton := []byte(`{"bones":[{"name":"root"}],"slots":[{"name":"slot","bone":"root","attachment":"region"}],"skins":{"default":{"slot":{"region":{"width":10,"height":10}}}}}`)
	atlas := []byte("page.png\nsize: 10, 10\nregion\n  rotate: false\n  xy: 0, 0\n  size: 10, 10\n  orig: 10, 10\n  offset: 0, 0\n")
	data, err := spine.Preprocess(skeleton, atlas)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile("testdata/spine_batch.ir", data, 0644); err != nil {
		panic(err)
	}
}
