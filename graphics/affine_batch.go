package graphics

import "github.com/onix-engine/onix/render"

func applyViewAffineBatchGo(instances []render.Instance2D, view [6]float32) {
	for index := range instances {
		instances[index].Model = multiplyAffine(view, instances[index].Model)
	}
}
