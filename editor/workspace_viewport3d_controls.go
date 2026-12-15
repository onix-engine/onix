package editor

import (
	"math"

	"github.com/onix-engine/onix/editor/resources/images/icons"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

type preview3DControl uint8

const (
	preview3DNone preview3DControl = iota
	preview3DBackground
	preview3DGrid
	preview3DQuality
	preview3DProjection
	preview3DGround
	preview3DLighting
	preview3DEnvironment
	preview3DIntensity
	preview3DRotation
	preview3DExposure
	preview3DShadows
	preview3DSnap
	preview3DStep
	preview3DFocus
	preview3DPlane
	preview3DSelectTool
	preview3DMoveTool
	preview3DRotateTool
	preview3DScaleTool
	preview3DHelpers
	preview3DSettings
)

type preview3DControlRow struct {
	label, value string
	action       preview3DControl
}

func (a *ModuleEditor) preview3DControlRows() [6]preview3DControlRow {
	s := a.settings.Viewport3D
	switch a.viewport3D.view.settingsPage {
	case 1:
		source := s.EnvironmentCamera
		if source == "" {
			source = "Auto (scene camera)"
		}
		return [6]preview3DControlRow{
			{"Lighting", [...]string{"Studio", "Scene"}[boolIndex(s.SceneLighting)], preview3DLighting},
			{"Environment source", source, preview3DEnvironment},
			{"Environment strength", [...]string{"0.25", "0.5", "1", "2", "4"}[max(-2, min(2, s.IntensityEV))+2], preview3DIntensity},
			{"Environment rotation", [...]string{"0°", "45°", "90°", "135°", "180°", "225°", "270°", "315°"}[s.Rotation%8], preview3DRotation},
			{"Exposure", [...]string{"−2 EV", "−1 EV", "0 EV", "+1 EV", "+2 EV"}[max(-2, min(2, s.ExposureEV))+2], preview3DExposure},
			{"Shadows", [...]string{"Off", "1024", "2048"}[s.Shadows%3], preview3DShadows},
		}
	default:
		step := "Auto"
		for i, value := range preview3DSnapSteps {
			if s.SnapStep == value {
				step = preview3DSnapLabels[i]
			}
		}
		return [6]preview3DControlRow{
			{"Background", [...]string{"Gradient sky", "Solid gray", "Environment", "Source default"}[s.Background%4], preview3DBackground},
			{"Snap step", step, preview3DStep},
			{"Antialiasing", [...]string{"Standard (1×)", "Supersample (2×)"}[boolIndex(s.Supersample)], preview3DQuality},
			{"Projection", [...]string{"Perspective", "Orthographic"}[boolIndex(a.viewport3D.view.orthographic)], preview3DProjection},
			{"Preview ground", "", preview3DGround},
			{"Grid plane", [...]string{"Auto", "XZ", "XY", "YZ"}[s.GridPlane%4], preview3DPlane},
		}
	}
}

func boolIndex(value bool) int {
	if value {
		return 1
	}
	return 0
}

var preview3DSnapSteps = [...]float32{0, 0.01, 0.1, 0.25, 0.5, 1, 2, 5, 10}
var preview3DSnapLabels = [...]string{"Auto", "0.01", "0.1", "0.25", "0.5", "1", "2", "5", "10"}

func cyclePreview3DValue[T comparable](current T, values []T, direction int) T {
	for i, value := range values {
		if value == current {
			return values[(i+direction+len(values))%len(values)]
		}
	}
	return values[0]
}

var viewport3DButtons = [...]struct {
	icon   icons.Name
	hint   string
	action preview3DControl
}{
	{icons.MousePointer, "Select", preview3DSelectTool},
	{icons.Move, "Move", preview3DMoveTool},
	{icons.Rotate, "Rotate", preview3DRotateTool},
	{icons.Scaling, "Scale", preview3DScaleTool},
	{icons.Focus, "Frame selection", preview3DFocus},
	{icons.Magnet, "Snap", preview3DSnap},
	{icons.Grid, "Grid", preview3DGrid},
	{icons.Eye, "Camera and lights", preview3DHelpers},
	{icons.Light, "Scene lighting", preview3DLighting},
	{icons.Setting, "View settings", preview3DSettings},
}

type viewport3DToolbar struct {
	groups [2]rect
	width  float32
}

func viewport3DToolbarLayout(v rect) viewport3DToolbar {
	width := clamp((v.W-26)/5, 1, 32)
	group := rect{X: v.X + 10, Y: v.Y + 10, W: width*5 + 6, H: 36}
	next := group
	next.X += group.W + 6
	if next.X+next.W > v.X+v.W-10 {
		next.X, next.Y = group.X, group.Y+40
	}
	return viewport3DToolbar{groups: [2]rect{group, next}, width: width}
}

func (bar viewport3DToolbar) button(i int) rect {
	group := bar.groups[i/5]
	return rect{X: group.X + 3 + float32(i%5)*bar.width, Y: group.Y + 3, W: bar.width, H: 30}
}

func (bar viewport3DToolbar) hit(x, y float32) preview3DControl {
	for i, button := range viewport3DButtons {
		if viewport3DContains(bar.button(i), x, y) {
			return button.action
		}
	}
	return preview3DNone
}

func (a *ModuleEditor) preview3DSettingsRect() rect {
	v := a.canvasBounds()
	group := viewport3DToolbarLayout(v).groups[1]
	y := group.Y + group.H + 6
	return rect{X: v.X + 10, Y: y, W: min(332, max(1, v.W-20)), H: min(222, max(v.Y+v.H-y-8, 1))}
}

func preview3DSettingsTabRect(p rect, index int) rect {
	w := (p.W - 12) / 2
	return rect{X: p.X + 6 + float32(index)*w, Y: p.Y + 6, W: w, H: 25}
}

func preview3DSettingsRowRect(p rect, index int) rect {
	h := max(1, (p.H-40)/6)
	return rect{X: p.X + 6, Y: p.Y + 35 + float32(index)*h, W: p.W - 12, H: h - 1}
}

func viewport3DContains(bounds rect, x, y float32) bool {
	return bounds.W > 0 && bounds.H > 0 && x >= bounds.X && x < bounds.X+bounds.W && y >= bounds.Y && y < bounds.Y+bounds.H
}

func (a *ModuleEditor) handleViewport3DControls(in *input.State) bool {
	p, v := in.Pointer(), &a.viewport3D.view
	if v.orientation.dragging {
		return false
	}
	bar := viewport3DToolbarLayout(a.canvasBounds())
	hover := bar.hit(p.X, p.Y)
	panel := a.preview3DSettingsRect()
	if hover != v.hoverTool {
		v.hoverTool = hover
		a.changedCanvas()
	}
	if v.settingsOpen && in.KeyPressed(input.KeyEscape) {
		v.settingsOpen = false
		a.changedCanvas()
		return true
	}
	if p.Pressed {
		if action := bar.hit(p.PressX, p.PressY); action != preview3DNone {
			a.applyViewport3DControl(action)
			return true
		}
		if v.settingsOpen {
			if !viewport3DContains(panel, p.PressX, p.PressY) {
				v.settingsOpen = false
				a.changedCanvas()
				return true
			}
			for i := range 2 {
				if viewport3DContains(preview3DSettingsTabRect(panel, i), p.PressX, p.PressY) {
					v.settingsPage = i
					a.changedCanvas()
					return true
				}
			}
			rows := a.preview3DControlRows()
			for i, row := range rows {
				area := preview3DSettingsRowRect(panel, i)
				if viewport3DContains(area, p.PressX, p.PressY) {
					direction := 1
					if p.PressX < area.X+area.W*.735 {
						direction = -1
					}
					a.stepViewport3DSetting(row.action, direction)
					return true
				}
			}
			return true
		}
	}
	return viewport3DContains(bar.groups[0], p.X, p.Y) || viewport3DContains(bar.groups[1], p.X, p.Y) || v.settingsOpen && viewport3DContains(panel, p.X, p.Y)
}

func (a *ModuleEditor) applyViewport3DControl(action preview3DControl) {
	v := &a.viewport3D.view
	switch action {
	case preview3DSelectTool, preview3DMoveTool, preview3DRotateTool, preview3DScaleTool:
		a.setViewport3DTool([...]viewport3DTool{viewport3DSelect, viewport3DMove, viewport3DRotate, viewport3DScale}[action-preview3DSelectTool])
		return
	case preview3DSettings:
		v.settingsOpen = !v.settingsOpen
		a.changedCanvas()
		return
	case preview3DHelpers:
		v.hideHelpers = !v.hideHelpers
		a.changedCanvas()
		return
	case preview3DFocus:
		a.action("focus")
	default:
		a.stepViewport3DSetting(action, 1)
	}
}

func (a *ModuleEditor) stepViewport3DSetting(action preview3DControl, direction int) {
	s, v := &a.settings.Viewport3D, &a.viewport3D.view
	switch action {
	case preview3DBackground:
		s.Background = uint8((int(s.Background) + 4 + direction) % 4)
	case preview3DGrid:
		s.HideGrid = !s.HideGrid
	case preview3DPlane:
		s.GridPlane = uint8((int(s.GridPlane) + 4 + direction) % 4)
	case preview3DQuality:
		s.Supersample = !s.Supersample
	case preview3DProjection:
		v.orthographic = !v.orthographic
		a.syncViewport3DProjection()
		a.changedCanvas()
		return
	case preview3DGround:
		s.Ground = !s.Ground
	case preview3DLighting:
		s.SceneLighting = !s.SceneLighting
	case preview3DEnvironment:
		next := ""
		for _, row := range a.viewport3D.rows {
			for _, part := range row.parts {
				if part.cameraSpec == nil {
					continue
				}
				if direction > 0 && part.cameraID > s.EnvironmentCamera && (next == "" || part.cameraID < next) || direction < 0 && (s.EnvironmentCamera == "" || part.cameraID < s.EnvironmentCamera) && part.cameraID > next {
					next = part.cameraID
				}
			}
		}
		s.EnvironmentCamera, s.SceneLighting = next, true
	case preview3DIntensity:
		s.IntensityEV = cyclePreview3DValue(s.IntensityEV, []int{-2, -1, 0, 1, 2}, direction)
	case preview3DExposure:
		s.ExposureEV = cyclePreview3DValue(s.ExposureEV, []int{-2, -1, 0, 1, 2}, direction)
	case preview3DRotation:
		s.Rotation = uint8((int(s.Rotation) + 8 + direction) % 8)
	case preview3DShadows:
		s.Shadows = uint8((int(s.Shadows) + 3 + direction) % 3)
	case preview3DSnap:
		a.settings.SnapToGrid = !a.settings.SnapToGrid
	case preview3DStep:
		s.SnapStep = cyclePreview3DValue(s.SnapStep, preview3DSnapSteps[:], direction)
	}
	a.report(saveEditorSettings(a.settings))
}

func drawViewport3DIcon(c *graphics.Canvas2D, icon icons.Name, area rect, color graphics.ColorRGBA) {
	size := min(float32(18), area.W-2)
	if size <= 0 {
		return
	}
	c.BindTexture(icons.Texture(icon, 36, 36, graphics.White))
	model := mgl32.Translate3D(area.X+(area.W-size)/2, area.Y+(area.H-size)/2, 0).Mul4(mgl32.Scale3D(size, size, 1))
	c.DrawTintedMatrices(model, mgl32.Ident3(), color, 1, [4][4]float32{})
}

func (a *ModuleEditor) drawViewport3DControls(c *graphics.Canvas2D) {
	v := &a.viewport3D.view
	bounds := a.canvasBounds()
	bar := viewport3DToolbarLayout(bounds)
	for _, group := range bar.groups {
		drawPreview3DOrientationShape(c, group, 7, rgba(28, 31, 39, 242), editorTheme.panelBorder, 1)
	}
	active := [...]bool{v.tool == viewport3DSelect, v.tool == viewport3DMove, v.tool == viewport3DRotate, v.tool == viewport3DScale, false,
		a.settings.SnapToGrid, !a.settings.Viewport3D.HideGrid, !v.hideHelpers, a.settings.Viewport3D.SceneLighting, v.settingsOpen}
	for i, b := range viewport3DButtons {
		area := bar.button(i)
		hover := v.hoverTool == b.action
		color := editorTheme.textMuted
		if hover || active[i] {
			fill := editorTheme.hover
			color = editorTheme.text
			if active[i] {
				fill, color = editorTheme.inputFocus, graphics.White
				if i >= 5 && !hover {
					fill, color = editorTheme.panelSoft, editorTheme.accent
				}
			}
			drawPreview3DOrientationShape(c, area, 5, fill, graphics.ColorRGBA{}, 0)
		}
		if b.action == preview3DHelpers && v.hideHelpers {
			b.icon = icons.EyeOff
		}
		drawViewport3DIcon(c, b.icon, area, color)
		if hover && !v.settingsOpen {
			w := float32(len(b.hint)*7 + 16)
			tip := rect{X: clamp(area.X+(area.W-w)/2, bounds.X+4, bounds.X+bounds.W-w-4), Y: bar.groups[1].Y + 41, W: w, H: 24}
			drawPreview3DOrientationShape(c, tip, 4, editorTheme.windowBG, editorTheme.panelBorder, 1)
			a.drawViewport3DText(c, "3d/tip", b.hint, mgl32.Vec2{tip.X + w/2, tip.Y + 12}, 12, scene.AnchorCenter, editorTheme.text)
		}
	}
	if !v.settingsOpen {
		return
	}
	panel := a.preview3DSettingsRect()
	drawPreview3DOrientationShape(c, panel, 7, editorTheme.panel, editorTheme.panelBorder, 1)
	for i, title := range [...]string{"Display", "Lighting"} {
		tab := preview3DSettingsTabRect(panel, i)
		fill := editorTheme.panelSoft
		if i == v.settingsPage {
			fill = editorTheme.inputFocus
		}
		drawPreview3DOrientationShape(c, tab, 4, fill, graphics.ColorRGBA{}, 0)
		a.drawViewport3DText(c, title, title, mgl32.Vec2{tab.X + tab.W/2, tab.Y + tab.H/2}, 12, scene.AnchorCenter, editorTheme.text)
	}
	rows := a.preview3DControlRows()
	for i, row := range rows {
		area := preview3DSettingsRowRect(panel, i)
		split := area.W * .47
		if area.H < 14 {
			break
		}
		c.PushClipRect(area.X, area.Y, split, area.H)
		a.drawViewport3DText(c, row.label, row.label, mgl32.Vec2{area.X + 5, area.Y + area.H/2}, 12, scene.AnchorCenterLeft, editorTheme.textMuted)
		c.PopClipRect()
		area.X, area.W = area.X+split, area.W-split
		if row.action == preview3DGround {
			toggle := rect{X: area.X + area.W - 36, Y: area.Y + area.H/2 - 8, W: 32, H: 16}
			fill, offset := editorTheme.hover, float32(2)
			if a.settings.Viewport3D.Ground {
				fill, offset = editorTheme.inputFocus, 18
			}
			drawPreview3DOrientationShape(c, toggle, 8, fill, graphics.ColorRGBA{}, 0)
			drawPreview3DOrientationShape(c, rect{X: toggle.X + offset, Y: toggle.Y + 2, W: 12, H: 12}, 6, editorTheme.text, graphics.ColorRGBA{}, 0)
			continue
		}
		drawPreview3DOrientationShape(c, area, 4, editorTheme.panelSoft, graphics.ColorRGBA{}, 0)
		inset := min(float32(19), area.W*.2)
		if row.action != preview3DQuality && row.action != preview3DLighting && row.action != preview3DProjection {
			for side := range 2 {
				angle := float32(1-2*side) * math.Pi / 2
				c.BindTexture(icons.Texture(icons.Arrow, 28, 28, editorTheme.textMuted))
				x := area.X + inset*.5 + float32(side)*(area.W-inset)
				model := mgl32.Translate3D(x, area.Y+area.H*.5, 0).Mul4(mgl32.HomogRotate3DZ(angle)).
					Mul4(mgl32.Translate3D(-7, -7, 0)).Mul4(mgl32.Scale3D(14, 14, 1))
				c.DrawTintedMatrices(model, mgl32.Ident3(), graphics.White, 1, [4][4]float32{})
			}
		} else {
			inset = 4
		}
		c.PushClipRect(area.X+inset, area.Y, area.W-2*inset, area.H)
		a.drawViewport3DText(c, [...]string{"3d/value0", "3d/value1", "3d/value2", "3d/value3", "3d/value4", "3d/value5"}[i], row.value, mgl32.Vec2{area.X + area.W/2, area.Y + area.H/2}, 12, scene.AnchorCenter, editorTheme.text)
		c.PopClipRect()
	}
}

func (a *ModuleEditor) viewport3DSnapStep() float32 {
	if step := a.settings.Viewport3D.SnapStep; step > 0 {
		return step
	}
	v := &a.viewport3D.view
	projection := a.viewport3D.world.GetRef[scene.Projection](v.camera)
	step, _ := preview3DGridLOD(preview3DWorldPerPixel(projection, v.distance/max(.05, a.zoom), a.canvasBounds()))
	return step
}
