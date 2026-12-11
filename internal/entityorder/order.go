// Package entityorder sorts entities by an integer key, breaking ties by ID.
package entityorder

import (
	"cmp"

	"github.com/onix-engine/onix/ecs"
)

type Entry struct {
	Entity ecs.Entity
	Order  int
}

func Compare(a, b Entry) int {
	if order := cmp.Compare(a.Order, b.Order); order != 0 {
		return order
	}
	return cmp.Compare(a.Entity, b.Entity)
}
