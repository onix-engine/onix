package html

import (
	"math"
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	uinode "github.com/onix-engine/onix/scene/node"
)

type htmlCSSAnimation struct {
	Track     style.AnimationTrack
	Elapsed   float64
	nextMatch int
}

type htmlCSSTransition struct {
	Config          style.TransformTransition
	Elapsed, Factor float64
}

// Static nodes retain only their immutable style and last displayed color.
// Store these inline in the map instead of allocating an animation per node.
type htmlAnimationBaseline struct {
	Computed   *style.ComputedStyle
	Foreground style.AnimationColor
}

type htmlNodeAnimation struct {
	Stylesheet   *css.Stylesheet
	Computed     *style.ComputedStyle
	PaintSource  *style.ComputedStyle
	PaintStyle   *style.ComputedStyle
	TrackScratch []htmlCSSAnimation
	Tracks       []htmlCSSAnimation
	Transitions  [style.AnimatedPropertyCount]htmlCSSTransition
	From         style.AnimationValue
	Current      style.AnimationValue
	Target       style.AnimationValue
	ReverseStart style.AnimationValue
	Viewport     style.Viewport
	sampleTime   float64
	activeIndex  int
	Active       style.AnimatedProperties
	changed      bool
}

func prepareHTMLNodeAnimation(state *htmlRenderState, node *uinode.Node, computed *style.ComputedStyle) *htmlNodeAnimation {
	baseline := state.AnimationBaselines[node]
	animation := state.Animations[node]
	if baseline.Computed == computed && (animation == nil || animation.Stylesheet == state.Stylesheet && animation.Viewport == state.Viewport) {
		return animation
	}
	// Inactive tracks retain their timeline without being sampled every frame.
	// Catch them up before matching tracks after a duration/play-state change.
	if animation != nil {
		sampleHTMLNodeAnimation(animation, state.AnimationTime-animation.sampleTime)
		animation.sampleTime = state.AnimationTime
	}
	needsMotion := computed.HasMotion()
	if state.AnimationBaselines == nil {
		state.AnimationBaselines = make(map[*uinode.Node]htmlAnimationBaseline)
	}
	if baseline.Computed == nil {
		baseline.Foreground = style.ColorForAnimation(computed.Color)
	}
	previousStyle := baseline.Computed
	baseline.Computed = computed
	state.AnimationBaselines[node] = baseline
	if !needsMotion {
		removeHTMLNodeAnimation(state, node)
		return nil
	}
	target := style.BaseAnimationValue(computed)
	target.Colors[style.AnimationForeground] = style.ColorForAnimation(computed.Color)
	if animation == nil {
		if state.Animations == nil {
			state.Animations = make(map[*uinode.Node]*htmlNodeAnimation)
		}
		previous := target
		current := target
		if previousStyle != nil {
			current = style.BaseAnimationValue(previousStyle)
			previous = current
			previous.Colors[style.AnimationForeground] = style.ColorForAnimation(previousStyle.Color)
		}
		animation = &htmlNodeAnimation{Computed: previousStyle, Current: current, Target: previous, sampleTime: state.AnimationTime}
		state.Animations[node] = animation
	}
	if animation.Computed != nil {
		for i, property := range style.AnimatedPropertyList {
			config := computed.TransitionFor(i)
			if !config.Enabled {
				animation.Active &^= property
				continue
			}
			if style.SameAnimatedProperty(animation.Target, target, property) {
				continue
			}
			from := animation.Current
			if property == style.AnimatedColor && from.Colors[style.AnimationForeground].Current != 0 {
				from.Colors[style.AnimationForeground] = baseline.Foreground
			}
			transition := &animation.Transitions[i]
			factor := float64(1)
			if animation.Active&property != 0 && style.SameAnimatedProperty(target, animation.ReverseStart, property) {
				progress := max(transition.Elapsed-transition.Config.Delay, 0) / transition.Config.Duration
				if transition.Config.Duration == 0 {
					progress = 1
				}
				eased := transition.Config.Timing.Sample(progress, false)
				factor = min(math.Abs(eased*transition.Factor+1-transition.Factor), 1)
				style.CopyAnimatedProperties(&animation.ReverseStart, animation.Target, property)
			} else {
				style.CopyAnimatedProperties(&animation.ReverseStart, from, property)
			}
			style.CopyAnimatedProperties(&animation.From, from, property)
			config.Duration *= factor
			if config.Delay < 0 {
				config.Delay *= factor
			}
			*transition = htmlCSSTransition{Config: config, Factor: factor}
			if config.Duration+config.Delay > 0 && !style.SameAnimatedProperty(animation.From, target, property) {
				animation.Active |= property
			} else {
				animation.Active &^= property
			}
		}
	}
	animation.Target = target
	tracks := style.CompileAnimationTracks(node, computed, state.Stylesheet, &style.QueryEnvironment{Viewport: state.Viewport, Styles: state.Styles, ContainerMetrics: state.StyleCache.ContainerMetrics})
	syncHTMLAnimationTracks(state, animation, tracks)
	animation.Computed, animation.Stylesheet, animation.Viewport = computed, state.Stylesheet, state.Viewport
	running := sampleHTMLNodeAnimation(animation, 0)
	syncHTMLAnimationActivity(state, node, animation, running)
	return animation
}

func syncHTMLAnimationActivity(state *htmlRenderState, node *uinode.Node, animation *htmlNodeAnimation, running bool) {
	if running {
		if animation.activeIndex == 0 {
			state.ActiveAnimations = append(state.ActiveAnimations, node)
			animation.activeIndex = len(state.ActiveAnimations)
		}
	} else {
		deactivateHTMLAnimation(state, animation)
	}
}

func deactivateHTMLAnimation(state *htmlRenderState, animation *htmlNodeAnimation) {
	if animation.activeIndex == 0 {
		return
	}
	index, last := animation.activeIndex-1, len(state.ActiveAnimations)-1
	node := state.ActiveAnimations[last]
	state.ActiveAnimations[index] = node
	state.Animations[node].activeIndex = index + 1
	state.ActiveAnimations[last] = nil
	state.ActiveAnimations = state.ActiveAnimations[:last]
	animation.activeIndex = 0
}

func removeHTMLNodeAnimation(state *htmlRenderState, node *uinode.Node) {
	if !htmlfeatures.Motion {
		return
	}
	if animation := state.Animations[node]; animation != nil {
		deactivateHTMLAnimation(state, animation)
		delete(state.Animations, node)
	}
}

func syncHTMLAnimationTracks(state *htmlRenderState, animation *htmlNodeAnimation, tracks []style.AnimationTrack) {
	if state.AnimationTrackHeads == nil {
		state.AnimationTrackHeads = make(map[string]int)
	}
	heads := state.AnimationTrackHeads
	defer clear(heads)
	for i := range animation.Tracks {
		old := &animation.Tracks[i]
		name := old.Track.Definition.Name
		old.nextMatch = heads[name]
		heads[name] = i + 1
	}
	next := slices.Grow(animation.TrackScratch[:0], len(tracks))[:len(tracks)]
	// Match names from the end, as CSS Animations specifies, retaining local time.
	for i := len(tracks) - 1; i >= 0; i-- {
		next[i] = htmlCSSAnimation{Track: tracks[i]}
		name := tracks[i].Definition.Name
		if head := heads[name]; head != 0 {
			old := &animation.Tracks[head-1]
			next[i].Elapsed = old.Elapsed
			heads[name] = old.nextMatch
		}
	}
	clear(animation.Tracks)
	animation.Tracks, animation.TrackScratch = next, animation.Tracks[:0]
}

func syncHTMLAnimations(state *htmlRenderState) {
	if !htmlfeatures.Motion {
		return
	}
	// A full sync already visits the tree. Pass display:none down once so each
	// descendant can discard stale animation state without an ancestor lookup.
	var visit func(*uinode.Node, bool)
	visit = func(node *uinode.Node, hidden bool) {
		if computed := state.Styles[node]; computed != nil {
			hidden = hidden || computed.Display == style.Keyword("none")
			if node.Type == uinode.ElementNode {
				if hidden {
					removeHTMLNodeAnimation(state, node)
					delete(state.AnimationBaselines, node)
				} else {
					prepareHTMLNodeAnimation(state, node, computed)
				}
			}
		}
		for _, child := range node.Children {
			visit(child, hidden)
		}
	}
	visit(state.Root, false)
	for node := range state.AnimationBaselines {
		if state.Styles[node] == nil {
			removeHTMLNodeAnimation(state, node)
			delete(state.AnimationBaselines, node)
		}
	}
}

func sampleHTMLNodeAnimation(animation *htmlNodeAnimation, delta float64) bool {
	value := animation.Target
	if animation.Computed.ColorInherited {
		value.Colors[style.AnimationForeground] = style.AnimationColor{Current: 1}
	}
	for i, property := range style.AnimatedPropertyList {
		if animation.Active&property == 0 {
			continue
		}
		transition := &animation.Transitions[i]
		transition.Elapsed += delta
		elapsed := transition.Elapsed - transition.Config.Delay
		if elapsed < 0 {
			style.CopyAnimatedProperties(&value, animation.From, property)
		} else if elapsed >= transition.Config.Duration {
			animation.Active &^= property
		} else {
			factor := transition.Config.Timing.Sample(elapsed/transition.Config.Duration, false)
			style.InterpolateAnimatedProperty(&value, animation.From, animation.Target, property, factor)
		}
	}
	running := animation.Active != 0
	for i := range animation.Tracks {
		active := &animation.Tracks[i]
		if !active.Track.Definition.Paused {
			active.Elapsed += delta
			if active.Track.Properties != 0 && active.Elapsed < active.Track.Definition.Delay+htmlAnimationActiveDuration(active.Track.Definition) {
				running = true
			}
		}
		if progress, applies, before := active.Track.Definition.Progress(active.Elapsed); applies {
			sampled := active.Track.Sample(progress, value, before)
			style.CopyAnimatedProperties(&value, sampled, active.Track.Properties)
		}
	}
	animation.Current = value
	return running
}

func advanceHTMLAnimations(world *ecs.World, state *htmlRenderState, delta float64) {
	if !htmlfeatures.Motion {
		return
	}
	if delta <= 0 {
		return
	}
	state.AnimationTime += delta
	for index := 0; index < len(state.ActiveAnimations); {
		node := state.ActiveAnimations[index]
		animation := state.Animations[node]
		previous := animation.Current
		running := sampleHTMLNodeAnimation(animation, state.AnimationTime-animation.sampleTime)
		animation.sampleTime = state.AnimationTime
		animation.changed = previous != animation.Current
		if animation.changed {
			state.AnimationRoots = append(state.AnimationRoots, node)
		}
		if running {
			index++
		} else {
			deactivateHTMLAnimation(state, animation)
		}
	}
	if len(state.AnimationRoots) == 0 {
		return
	}
	state.AnimationComposition.Batch = true
	// Coalesce changed subtrees after sampling every animation. Memoize shared
	// ancestor paths so nested animations do not repeat either traversal.
	hasChangedAncestor := func(node *uinode.Node, changed bool) bool {
		animation := state.Animations[node]
		return changed || animation != nil && animation.changed
	}
	for _, node := range state.AnimationRoots {
		if !state.NodeFlags.resolve(node.Parent, htmlNodeParent, hasChangedAncestor) {
			applyHTMLAnimatedSubtree(world, state, node)
		}
	}
	state.NodeFlags.clear()
	state.AnimationComposition.Batch = false
	state.AnimationComposition.clear()
	for _, node := range state.AnimationRoots {
		state.Animations[node].changed = false
	}
	clear(state.AnimationRoots)
	state.AnimationRoots = state.AnimationRoots[:0]
}

func applyHTMLAnimatedSubtree(world *ecs.World, state *htmlRenderState, node *uinode.Node) {
	if computed := state.Styles[node]; computed != nil && computed.Display == style.Keyword("none") {
		return
	}
	if rendered := state.RenderNodes[node]; rendered != nil {
		for _, entity := range rendered.Entities {
			applyHTMLAnimatedVisual(world, state, entity, node)
		}
	}
	for _, child := range node.Children {
		applyHTMLAnimatedSubtree(world, state, child)
	}
}

func syncHTMLNodeTransform(world *ecs.World, state *htmlRenderState, entity ecs.Entity, node *uinode.Node, computed *style.ComputedStyle) {
	if state == nil || computed == nil || node == nil {
		return
	}
	if htmlfeatures.Motion {
		for current := node; current != nil; current = current.Parent {
			if value := state.Styles[current]; value != nil && current.Type == uinode.ElementNode {
				prepareHTMLNodeAnimation(state, current, value)
			}
		}
	}
	applyHTMLAnimatedVisual(world, state, entity, node)
}

func applyHTMLAnimatedVisual(world *ecs.World, state *htmlRenderState, entity ecs.Entity, node *uinode.Node) {
	child := world.GetRef[htmlChild](entity)
	if child == nil {
		return
	}
	transform := world.GetRef[scene.UITransform](entity)
	if transform == nil {
		return
	}
	if !state.AnimationComposition.Batch {
		defer state.AnimationComposition.clear()
	}
	ownNode := node
	if ownNode.Type == uinode.TextNode {
		ownNode = ownNode.Parent
	}
	visual := state.animationVisualValue(node)
	opacity, foreground := visual.Opacity, visual.Foreground
	if htmlfeatures.Transform || htmlfeatures.Motion {
		applyHTMLVisualTransform(world, state, entity, node, ownNode, child, transform, &visual)
	}
	if sprite := world.GetRef[scene.Sprite2D](entity); sprite != nil && sprite.Alpha != float32(opacity) {
		updated := world.GetMut[scene.Sprite2D](entity)
		updated.Alpha = float32(opacity)
	}
	if text := world.GetRef[scene.Text2D](entity); text != nil {
		lcd := false
		if computed := state.Styles[ownNode]; computed != nil {
			lcd = computed.TextOpaqueBackdrop && !computed.TextInOpacityGroup && opacity == 1
		}
		if text.Alpha != float32(opacity) || text.LCD != lcd {
			updated := world.GetMut[scene.Text2D](entity)
			updated.Alpha, updated.LCD = float32(opacity), lcd
		}
	}
	if !htmlfeatures.Motion {
		return
	}
	if baseline, ok := state.AnimationBaselines[ownNode]; ok && baseline.Foreground != foreground {
		baseline.Foreground = foreground
		state.AnimationBaselines[ownNode] = baseline
	}
	applyHTMLAnimatedPaint(world, state, entity, ownNode, child, foreground)
}

// A build without transforms or animations still applies inherited opacity
// and text antialiasing, but needs no CSS coordinate composition.
func applyHTMLVisualTransform(world *ecs.World, state *htmlRenderState, entity ecs.Entity, node, ownNode *uinode.Node, child *htmlChild, transform *scene.UITransform, visual *htmlAnimationVisualValue) {
	// A generated control/clip container already carries the DOM transforms
	// above its node; only compose the portion below that ECS parent.
	var stop *uinode.Node
	originOffset := child.scrollOrigin
	if parent, ok := world.Get[scene.Parent](entity); ok {
		if ancestor := world.GetRef[htmlChild](parent.Entity); ancestor != nil && ancestor.Owner == child.Owner {
			stop = ancestor.Node
			// Reparented visuals use coordinates relative to their generated
			// container, while CSS transform origins remain in page coordinates.
			if clip, ok := state.OverflowEntities[parent.Entity]; ok {
				originOffset = mgl32.Vec2{float32(clip.rect.X), float32(clip.rect.Y)}
			} else if box := state.boxForNode(stop); box != nil {
				rect := box.BorderBox()
				originOffset = mgl32.Vec2{float32(rect.X), float32(rect.Y)}
			}
		}
	}
	translation := transform.Translation.Resolve(scene.UIResolveContext{})
	scrollContent := world.GetRef[ScrollContent](entity)
	if scrollContent != nil && scrollContent.Area == 0 && state.Reconciling {
		// Emitted visuals have fresh layout coordinates. Scroll routing has
		// yet to bind them to their viewport, so ignore the retained position.
		scrollContent = nil
	}
	if scrollContent != nil {
		// CSS origins use layout coordinates before scroll and sticky offsets.
		translation = mgl32.Vec2{scrollContent.X, scrollContent.Y}
	}
	translation = translation.Sub(child.transformOffset)
	matrix := mgl32.Ident4()
	composed := state.animationTransformValue(node, stop, visual.Transform)
	if composed.Count != 0 {
		matrix = composed.Matrix.shifted(child.offset.Sub(originOffset).Sub(translation))
	}
	ownOnly := composed.Count == 0
	if composed.Count == 1 && ownNode != stop {
		ownOnly = visual.Transformed
		if ownNode != node {
			ownOnly = state.animationVisualValue(ownNode).Transformed
		}
	}
	// Keep single-node transforms in their authored representation, preserving
	// complete turns for spinning animations and the inspectable CSS pivot.
	rotation, scale, pivot, skew := float32(0), mgl32.Vec2{1, 1}, mgl32.Vec2{}, mgl32.Vec2{}
	offset := mgl32.Vec2{matrix[12], matrix[13]}
	linear := mgl32.Mat4{}
	if node != stop {
		if box := state.boxForNode(ownNode); ownOnly && ownNode != stop && box != nil {
			value := style.AnimationValue{ScaleX: 1, ScaleY: 1}
			animation, computed := state.Animations[ownNode], state.Styles[ownNode]
			if animation != nil {
				value = animation.Current
			} else if composed.Count != 0 && computed != nil {
				value = style.BaseAnimationValue(computed)
			}
			rect := box.BorderBox()
			rotation, scale = float32(value.Rotation*math.Pi/180), mgl32.Vec2{float32(value.ScaleX), float32(value.ScaleY)}
			skew[0] = float32(value.SkewX * math.Pi / 180)
			if rotation != 0 || skew[0] != 0 || scale != (mgl32.Vec2{1, 1}) || animation != nil && animation.Active&style.AnimatedTransform != 0 {
				pivot = mgl32.Vec2{float32(rect.X+style.ResolveLength(computed.TransformOriginX, rect.Width)) - originOffset.X() + child.offset.X() - translation.X(), float32(rect.Y+style.ResolveLength(computed.TransformOriginY, rect.Height)) - originOffset.Y() + child.offset.Y() - translation.Y()}
			}
			tx, ty := style.ResolveAnimatedTranslation(value, rect.Width, rect.Height)
			offset = mgl32.Vec2{float32(tx), float32(ty)}
		} else {
			linear = matrix
			linear[12], linear[13] = 0, 0
		}
	}
	delta := offset.Sub(child.transformOffset)
	if transform.Rotation != rotation || transform.Scale != scale || transform.Pivot != pivot || transform.Skew != skew || transform.LinearMatrix != linear || delta != (mgl32.Vec2{}) {
		updated := world.GetMut[scene.UITransform](entity)
		updated.Rotation, updated.Scale, updated.Pivot, updated.Skew, updated.LinearMatrix = rotation, scale, pivot, skew, linear
		if delta != (mgl32.Vec2{}) {
			updated.Translation.X.Value += delta.X()
			updated.Translation.Y.Value += delta.Y()
			world.GetMut[htmlChild](entity).transformOffset = offset
			if scrollContent != nil {
				content := world.GetMut[ScrollContent](entity)
				content.X += delta.X()
				content.Y += delta.Y()
			}
		}
	}
}

func htmlAnimationActiveDuration(definition style.CSSAnimation) float64 {
	if definition.Duration == 0 {
		return 0
	}
	return definition.Duration * definition.Iterations
}

func syncHTMLAnimationChanges(state *htmlRenderState) {
	if !htmlfeatures.Motion {
		return
	}
	for _, change := range state.StyleChanges {
		if change.Tree {
			syncHTMLAnimations(state)
			return
		}
		if computed := state.Styles[change.Node]; computed != nil && change.Node.Type == uinode.ElementNode {
			prepareHTMLNodeAnimation(state, change.Node, computed)
		}
	}
}
