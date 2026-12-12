package project

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/scene"
)

func modContentSize(c ModComponents) (width, height float32) {
	if len(c.Size) == 2 {
		width, height = c.Size[0], c.Size[1]
	}
	if c.Sprite != nil && len(c.Sprite.Size) == 2 {
		width, height = c.Sprite.Size[0], c.Sprite.Size[1]
	}
	return
}

func (r *Resources) AppendModContent2D(b *ecs.Bundle, c ModComponents) error {
	r.AppendModContentSize(b, c)
	if err := r.AppendModContentSprite(b, c); err != nil {
		return err
	}
	r.AppendModContentMaterial(b, c)
	if err := r.AppendModContentShader2D(b, c); err != nil {
		return err
	}
	if err := r.AppendModContentText(b, c); err != nil {
		return err
	}
	return r.AppendModContentCamera2D(b, c)
}

func (*Resources) AppendModContentSize(b *ecs.Bundle, c ModComponents) {
	if len(c.Size) == 2 {
		b.Put(scene.Size2D{Width: c.Size[0], Height: c.Size[1]})
	}
}

func (r *Resources) AppendModContentSprite(b *ecs.Bundle, c ModComponents) error {
	if s := c.Sprite; s != nil {
		tint := graphics.White
		color := s.Color
		if s.Texture != nil {
			color = s.Texture.Color
		}
		if color != "" {
			var err error
			tint, err = ParseColor(color, 1)
			if err != nil {
				return err
			}
		}
		value := scene.NewSprite2D()
		if s.Texture != nil && (s.Texture.Image != "" || s.Texture.Atlas != "") {
			texture, err := r.texture(s.Texture)
			if err != nil {
				return err
			}
			value = scene.Sprite2DFromTexture(texture)
			if slice := s.Texture.Slice; slice != nil {
				if err := slice.Validate(texture.LogicalWidth(), texture.LogicalHeight()); err != nil {
					return err
				}
				value.Slice = &scene.NineSlice2D{Left: float32(slice.Left), Right: float32(slice.Right), Top: float32(slice.Top), Bottom: float32(slice.Bottom)}
			}
		} else {
			value.Shape = scene.RoundedRectShape2D(tint, 0)
		}
		if c.Shader != nil && c.Shader.HasSource() {
			if value.Texture == nil {
				value.Texture = graphics.CreateTextureByColor(tint)
				value.Shape = scene.Shape2D{}
			}
		}
		width, height := modContentSize(c)
		if width > 0 {
			value.Width = width
		}
		if height > 0 {
			value.Height = height
		}
		if s.Alpha != nil {
			value.Alpha = *s.Alpha
		}
		b.Put(value)
	}
	return nil
}

func (*Resources) AppendModContentMaterial(b *ecs.Bundle, c ModComponents) {
	if spec := c.Material; spec != nil {
		material := &ModMaterial2D{Custom: spec.Custom}
		b.Put(scene.MeshMaterial2D[ModMaterial2D]{Material: material})
	}
}

func (r *Resources) AppendModContentShader2D(b *ecs.Bundle, c ModComponents) error {
	if c.Shader != nil && c.Model == nil {
		return appendModShader(r, b, c.Shader, (*modShaderResource).spriteProgram)
	}
	return nil
}

func (r *Resources) AppendModContentText(b *ecs.Bundle, c ModComponents) error {
	if t := c.Text; t != nil {
		value := scene.NewText2D(t.Value)
		if t.Font != "" {
			font, err := r.Font(t.Font)
			if err != nil {
				return err
			}
			value.Font = font
		}
		if t.FontSize > 0 {
			value.FontSize = t.FontSize
		}
		if err := configureTextLayout(&value, t, "module text"); err != nil {
			return err
		}
		value.OutlineWidth, value.MaxWidth = t.OutlineWidth, t.MaxWidth
		if t.Color != "" {
			color, err := ParseColor(t.Color, 1)
			if err != nil {
				return err
			}
			value.Color = color
		}
		if t.OutlineColor != "" {
			color, err := ParseColor(t.OutlineColor, 1)
			if err != nil {
				return err
			}
			value.OutlineColor = color
		}
		if t.Shadow != nil {
			color, err := ParseColor(t.Shadow.Color, 1)
			if err != nil {
				return err
			}
			value.ShadowX, value.ShadowY, value.ShadowColor = t.Shadow.OffsetX, t.Shadow.OffsetY, color
		}
		b.Put(value)
	}
	return nil
}

func (*Resources) AppendModContentCamera2D(b *ecs.Bundle, c ModComponents) error {
	if spec := c.Camera2D; spec != nil {
		camera := scene.NewCamera()
		camera.Order, camera.Viewport = spec.Order, spec.Viewport
		if spec.Clear != nil {
			camera.Clear = *spec.Clear
		}
		if spec.ClearColor != "" {
			color, err := ParseColor(spec.ClearColor, 1)
			if err != nil {
				return err
			}
			camera.ClearColor = color
		}
		projection := scene.OrthographicProjection2D()
		if spec.Scale > 0 {
			projection.Orthographic.Scale = spec.Scale
		}
		b.Put(camera)
		b.Put(scene.Camera2D{})
		b.Put(projection)
	}
	return nil
}

func (r *Resources) AppendModContentAnimation(b *ecs.Bundle, c ModComponents) error {
	width, height := modContentSize(c)
	if a := c.Animation; a != nil {
		clip := r.modClips[a]
		if clip == nil {
			var err error
			clip, err = r.compileAnimationClipSpec(a.Clip, "module animation")
			if err != nil {
				return err
			}
			if r.modClips == nil {
				r.modClips = make(map[*AnimationComponentSpec]*scene.AnimationClip)
			}
			r.modClips[a] = clip
		}
		animator := scene.NewAnimator(clip, a.Clip.Loop)
		if a.Speed > 0 {
			animator.Speed = a.Speed
		}
		if c.Sprite == nil && len(clip.TextureTracks) > 0 {
			sprite := scene.Sprite2DFromTexture(animator.CurrentTexture())
			if width > 0 {
				sprite.Width = width
			}
			if height > 0 {
				sprite.Height = height
			}
			b.Put(sprite)
		}
		b.Put(animator)
	}
	return nil
}

func configureTextLayout(text *scene.Text2D, component *TextComponentSpec, id string) error {
	if component.WrapWidth < 0 || math.IsNaN(float64(component.WrapWidth)) || math.IsInf(float64(component.WrapWidth), 0) {
		return errors.New("game object " + strconv.Quote(id) + " wrap width must be finite and non-negative")
	}
	if component.LetterSpacing < 0 || math.IsNaN(float64(component.LetterSpacing)) || math.IsInf(float64(component.LetterSpacing), 0) {
		return errors.New("game object " + strconv.Quote(id) + " letter spacing must be finite and non-negative")
	}
	if component.LineHeight < 0 || math.IsNaN(float64(component.LineHeight)) || math.IsInf(float64(component.LineHeight), 0) {
		return errors.New("game object " + strconv.Quote(id) + " line height must be finite and non-negative")
	}
	text.WrapWidth = component.WrapWidth
	text.LetterSpacing = component.LetterSpacing
	text.LineHeight = component.LineHeight
	switch strings.ToLower(strings.TrimSpace(component.WrapMode)) {
	case "", "words":
		text.WrapMode = scene.TextWrapWords
	case "newlines":
		text.WrapMode = scene.TextWrapNewlines
	case "none":
		text.WrapMode = scene.TextWrapNone
	default:
		return errors.New("game object " + strconv.Quote(id) + " unsupported text wrap mode " + strconv.Quote(component.WrapMode))
	}
	switch strings.ToLower(strings.TrimSpace(component.TextAlignment)) {
	case "", "left":
		text.TextAlignment = scene.TextAlignLeft
	case "center":
		text.TextAlignment = scene.TextAlignCenter
	case "right":
		text.TextAlignment = scene.TextAlignRight
	default:
		return errors.New("game object " + strconv.Quote(id) + " unsupported text alignment " + strconv.Quote(component.TextAlignment))
	}
	return nil
}
