//go:build !wechat

package project

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
)

type startupImages struct{}

func (*startupImages) BindStartupImages(*ecs.World)                        {}
func (*startupImages) startupTexture(textureResourceKey) *graphics.Texture { return nil }
