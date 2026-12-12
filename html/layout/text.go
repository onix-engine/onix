package layout

import (
	"hash/maphash"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"weak"

	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/resource"
	uinode "github.com/onix-engine/onix/scene/node"
)

type TextLayoutOptions struct {
	Context            *layoutContext
	Face               *font.Face
	StyleMap           style.Map
	Reuse              *Box
	InlineBoxes        map[*uinode.Node]*Box
	Node               *uinode.Node
	FlowBoxes          []*Box
	InlineBoxFragments []inlineBoxFragment
	AbsoluteContaining Rect
	Width              float64
	FlowHeight         float64
	ContentHeight      float64
	OriginY            float64
	OriginX            float64
}

type layoutContext struct {
	err                   error
	imageSizes            map[string]imageSizeResult
	retained              *Cache
	boldFace              *font.Face
	floatContext          *floatContext
	lineItems             []lineItem
	inlineSegments        []inlineSegment
	controlTokens         []controlToken
	shapeGlyphs           []shapedGlyph
	textScratch           []textLayoutScratch
	retention             [4]reuse.Retention
	uncached              int
	textDepth             int
	reserveScrollbarSpace bool
}

type textLayoutScratch struct {
	lineItems      []lineItem
	inlineSegments []inlineSegment
	controlTokens  []controlToken
	shapeGlyphs    []shapedGlyph
	retention      [4]reuse.Retention
}

func (scratch *textLayoutScratch) trim() {
	scratch.lineItems = scratch.retention[0].Trim(scratch.lineItems[:0], 64)
	scratch.inlineSegments = scratch.retention[1].Trim(scratch.inlineSegments[:0], 64)
	scratch.controlTokens = scratch.retention[2].Trim(scratch.controlTokens[:0], 64)
	scratch.shapeGlyphs = scratch.retention[3].Trim(scratch.shapeGlyphs[:0], 256)
}

func (ctx *layoutContext) trim() {
	scratch := textLayoutScratch{ctx.lineItems, ctx.inlineSegments, ctx.controlTokens, ctx.shapeGlyphs, ctx.retention}
	scratch.trim()
	ctx.lineItems, ctx.inlineSegments = scratch.lineItems, scratch.inlineSegments
	ctx.controlTokens, ctx.shapeGlyphs, ctx.retention = scratch.controlTokens, scratch.shapeGlyphs, scratch.retention
	for index := range ctx.textScratch {
		ctx.textScratch[index].trim()
	}
}

type textShapeResult struct {
	glyphs []shapedGlyph
	width  float64
	bytes  int
}

type imageSizeResult struct {
	width  float64
	height float64
	valid  bool
}

func newLayoutContext() *layoutContext {
	return &layoutContext{}
}

var layoutContextPool = sync.Pool{New: func() any { return newLayoutContext() }}

func releaseLayoutContext(ctx *layoutContext) {
	ctx.reset()
	layoutContextPool.Put(ctx)
}

func (ctx *layoutContext) reset() {
	ctx.lineItems = reuse.Reset(ctx.lineItems, 4096)
	ctx.inlineSegments = reuse.Reset(ctx.inlineSegments, 4096)
	ctx.controlTokens = reuse.Reset(ctx.controlTokens, 4096)
	ctx.shapeGlyphs = reuse.Reset(ctx.shapeGlyphs, 4096)
	if cap(ctx.textScratch) > 32 {
		ctx.textScratch = nil
	} else {
		for index := range ctx.textScratch {
			ctx.textScratch[index].reset()
		}
	}
	if len(ctx.imageSizes) > 256 {
		ctx.imageSizes = nil
	} else {
		clear(ctx.imageSizes)
	}
	ctx.floatContext, ctx.retained, ctx.boldFace, ctx.err = nil, nil, nil, nil
	ctx.uncached, ctx.textDepth = 0, 0
	ctx.reserveScrollbarSpace = false
	ctx.retention = [4]reuse.Retention{}
}

func (scratch *textLayoutScratch) reset() {
	// Bound each cached buffer; large documents should not inflate the pool.
	const maxCapacity = 4096
	scratch.lineItems = reuse.Reset(scratch.lineItems, maxCapacity)
	scratch.inlineSegments = reuse.Reset(scratch.inlineSegments, maxCapacity)
	scratch.controlTokens = reuse.Reset(scratch.controlTokens, maxCapacity)
	scratch.shapeGlyphs = reuse.Reset(scratch.shapeGlyphs, maxCapacity)
	scratch.retention = [4]reuse.Retention{}
}

// UsedLineHeight resolves the used value of line-height for a shaped face.
// The computed style stores a 1.2 fallback for `normal`, but Chromium derives
// the normal value from the selected face metrics instead of that fallback.
func UsedLineHeight(computed *style.ComputedStyle, face *font.Face) float64 {
	if computed == nil {
		return 0
	}
	fontSize := computed.FontSize.LengthPx
	if fontSize <= 0 {
		fontSize = 16
	}
	customFamily := computed.FontFamily.Kind != style.ValueKeyword || !isGenericFontFamily(computed.FontFamily.Keyword)
	if computed.LineHeightNormal && customFamily && face != nil && face.Head.UnitsPerEm > 0 {
		descent := float64(face.Hhea.Descent)
		if descent > 0 {
			descent = 0
		}
		natural := float64(face.Hhea.Ascent) - descent + float64(face.Hhea.LineGap)
		if natural > 0 {
			return natural * (fontSize / float64(face.Head.UnitsPerEm))
		}
	}
	if computed.LineHeight.Kind == style.ValueLengthPx && computed.LineHeight.LengthPx > 0 {
		return computed.LineHeight.LengthPx
	}
	return fontSize * 1.2
}

func isGenericFontFamily(keyword string) bool {
	// Onix projects use `ui` as the registered name of their UI face; it is not
	// one of the CSS generic family keywords.
	switch keyword {
	case "sans-serif", "serif", "monospace", "system-ui", "cursive", "fantasy":
		return true
	default:
		return false
	}
}

func layoutText(options TextLayoutOptions) ([]TextFragment, []ImageFragment, []ControlFragment, []inlineBoxFragment, float64, error) {
	if options.Node == nil {
		return nil, nil, nil, nil, 0, nil
	}
	if options.Context != nil {
		ctx := options.Context
		parent := textLayoutScratch{
			lineItems:      ctx.lineItems,
			inlineSegments: ctx.inlineSegments,
			controlTokens:  ctx.controlTokens,
			shapeGlyphs:    ctx.shapeGlyphs,
			retention:      ctx.retention,
		}
		depth := ctx.textDepth
		if depth == len(ctx.textScratch) {
			ctx.textScratch = append(ctx.textScratch, textLayoutScratch{})
		}
		scratch := ctx.textScratch[depth]
		ctx.lineItems = scratch.lineItems
		ctx.inlineSegments = scratch.inlineSegments
		ctx.controlTokens = scratch.controlTokens
		ctx.shapeGlyphs = scratch.shapeGlyphs[:0]
		ctx.retention = scratch.retention
		ctx.textDepth++
		defer func() {
			ctx.textDepth--
			ctx.textScratch[depth] = textLayoutScratch{
				lineItems:      ctx.lineItems,
				inlineSegments: ctx.inlineSegments,
				controlTokens:  ctx.controlTokens,
				shapeGlyphs:    ctx.shapeGlyphs[:0],
				retention:      ctx.retention,
			}
			ctx.lineItems = parent.lineItems
			ctx.inlineSegments = parent.inlineSegments
			ctx.controlTokens = parent.controlTokens
			ctx.shapeGlyphs = parent.shapeGlyphs
			ctx.retention = parent.retention
		}()
	}

	containerStyle, _ := options.StyleMap.Get(options.Node)
	firstLineIndent := resolveLength(containerStyle.TextIndent, options.Width)
	if firstLineIndent < 0 {
		firstLineIndent = 0
	}

	segments := collectInlineSegmentsWithIndex(options.Node, options.StyleMap, options.Context, options.InlineBoxes)
	if len(segments) == 0 && len(options.FlowBoxes) == 0 {
		clear(options.InlineBoxFragments)
		return nil, nil, nil, nil, 0, nil
	}

	line := 0
	penY := options.OriginY
	maxY := options.OriginY
	var fragments []TextFragment
	var imageFragments []ImageFragment
	var controlFragments []ControlFragment
	if options.Reuse != nil {
		fragments = options.Reuse.TextFragments[:0]
		imageFragments = options.Reuse.ImageFragments[:0]
		controlFragments = options.Reuse.ControlFragments[:0]
	}
	inlineBoxFragments := options.InlineBoxFragments[:0]
	prevEndedWithSpace := true
	currentWidth := firstLineIndent
	flowBoxIndex := 0
	previousMarginBottom := 0.0
	lineX, lineWidth := options.OriginX, options.Width
	var lineHeightBasis float64
	if htmlfeatures.Float {
		lineHeightBasis = maxFloat(UsedLineHeight(containerStyle, options.Face), 1)
	} else if options.Context != nil {
		// Use the same edge subtraction as floatContext.bounds for fractional coordinates.
		lineWidth = maxFloat(lineX+lineWidth-lineX, 0)
	}
	updateLineBounds := func(height float64) {
		if htmlfeatures.Float && options.Context != nil {
			lineX, lineWidth, _ = options.Context.floatContext.bounds(options.OriginX, penY, options.Width, height)
		}
	}
	updateLineBounds(lineHeightBasis)
	var currentLine []lineItem
	lineItemsUsed := 0
	trimStart, trimEnd := textBoxTrimming(containerStyle, fontForStyle(options.Face, containerStyle, options.Context))
	lastLine := false
	if options.Context != nil {
		currentLine = options.Context.lineItems[:0]
		defer func() {
			// A pooled buffer can be much larger than this paragraph. Include
			// flushed lines, but leave its already-zero spare capacity alone.
			used := max(lineItemsUsed, len(currentLine))
			options.Context.retention[0].Record(used)
			clear(currentLine[:used])
			options.Context.lineItems = currentLine[:0]
		}()
	}

	flushLine := func() {
		if len(currentLine) == 0 {
			return
		}
		// text-overflow: ellipsis truncates nowrap content that exceeds the
		// line box (CSS Overflow 3 §7), matching Chromium's single-line behavior.
		if containerStyle.TextOverflow.Keyword == "ellipsis" && currentWidth > lineWidth+0.01 {
			lineItemsUsed = max(lineItemsUsed, len(currentLine))
			for index := len(currentLine) - 1; index >= 0; index-- {
				item := &currentLine[index]
				if item.Kind != inlineSegmentText {
					break
				}
				start := currentWidth - item.Width
				if start >= lineWidth && index > 0 {
					currentWidth = start
					currentLine = currentLine[:index]
					continue
				}
				face := fontForStyle(options.Face, item.Style, options.Context)
				ellipsis, ellipsisWidth, err := shapeToken(face, textToken{Text: "…"}, item.Style.FontSize.LengthPx, item.Style.LetterSpacing.LengthPx, options.Context)
				if err != nil || face == nil {
					break
				}
				available := lineWidth - start - ellipsisWidth
				if available < 0 && index > 0 {
					currentWidth = start
					currentLine = currentLine[:index]
					continue
				}
				fit, prefixWidth := 0, 0.0
				if len(item.Glyphs) != 0 && (index == 0 || item.Glyphs[0].Advance <= available+0.01) {
					fit, prefixWidth = fitGlyphRun(item.Glyphs, maxFloat(available, 0))
				}
				item.Glyphs = item.Glyphs[:fit]
				item.Ellipsis = ellipsis
				item.EllipsisX = prefixWidth
				item.Width = item.EllipsisX + ellipsisWidth
				currentWidth = start + item.Width
				break
			}
		}
		baseline := 0.0
		descent := math.Inf(-1)
		newGlyphs := 0
		nextFragment := len(fragments)
		for _, item := range currentLine {
			baseline = math.Max(baseline, item.Ascent)
			descent = math.Max(descent, item.Descent)
			if item.Kind == inlineSegmentText {
				needed := len(item.Glyphs) + len(item.Ellipsis)
				if nextFragment >= cap(fragments) || cap(fragments[:cap(fragments)][nextFragment].Glyphs) < needed {
					newGlyphs += needed
				}
				nextFragment++
			}
		}
		// New fragments share one line allocation. Bound each view's capacity
		// so appending to one fragment cannot overwrite its neighbor's glyphs.
		var lineGlyphs []GlyphFragment
		if newGlyphs > 0 {
			lineGlyphs = make([]GlyphFragment, newGlyphs)
		}
		lineHeight := baseline + descent
		updateLineBounds(lineHeight)
		startTrim, endTrim := 0.0, 0.0
		if line == 0 {
			startTrim = trimStart
		}
		if lastLine {
			endTrim = trimEnd
		}
		baseline -= startTrim
		cursorX := lineX
		switch containerStyle.TextAlign.Keyword {
		case "center":
			cursorX += (lineWidth - currentWidth) / 2
		case "right", "end":
			cursorX += lineWidth - currentWidth
		}
		if line == 0 && firstLineIndent > 0 {
			cursorX += firstLineIndent
		}
		for _, item := range currentLine {
			top := penY + baseline - item.Ascent
			switch item.Kind {
			case inlineSegmentBox:
				inlineBoxFragments = append(inlineBoxFragments, inlineBoxFragment{
					Box:  item.Box,
					Rect: Rect{X: cursorX, Y: top, Width: item.Width, Height: item.Height},
				})
			case inlineSegmentImage:
				imageFragments = append(imageFragments, ImageFragment{
					Node:  item.Node,
					Style: item.Style,
					Line:  line,
					Rect: Rect{
						X:      cursorX + item.Margin.Left,
						Y:      top + item.Margin.Top,
						Width:  item.Width - item.Margin.Left - item.Margin.Right,
						Height: item.Height - item.Margin.Top - item.Margin.Bottom,
					},
				})
			case inlineSegmentText:
				fragment := TextFragment{
					IsPlaceholder: item.IsPlaceholder,
					Node:          item.Node,
					Text:          item.Text,
					Style:         item.Style,
					Line:          line,
					Rect:          Rect{X: cursorX, Y: top, Width: item.Width, Height: item.Ascent + item.Descent},
				}
				if len(fragments) < cap(fragments) {
					previous := fragments[:cap(fragments)][len(fragments)]
					fragment.Glyphs = previous.Glyphs[:0]
					if len(item.Ellipsis) != 0 {
						fragment.Text = ellipsisRunText(item.Glyphs, previous.Text)
					}
				} else if len(item.Ellipsis) != 0 {
					fragment.Text = ellipsisRunText(item.Glyphs, "")
				}
				if needed := len(item.Glyphs) + len(item.Ellipsis); cap(fragment.Glyphs) < needed {
					fragment.Glyphs = lineGlyphs[:0:needed]
					lineGlyphs = lineGlyphs[needed:]
				}
				for _, glyph := range item.Glyphs {
					fragment.Glyphs = append(fragment.Glyphs, GlyphFragment{
						Rune:    glyph.Rune,
						X:       cursorX + (glyph.X - item.GlyphOffset),
						Y:       top + item.Ascent,
						PenX:    float32(cursorX + (float64(glyph.PenX) - item.GlyphOffset)),
						Advance: glyph.Advance,
					})
				}
				if len(item.Ellipsis) != 0 {
					for _, glyph := range item.Ellipsis {
						fragment.Glyphs = append(fragment.Glyphs, GlyphFragment{
							Rune: glyph.Rune, X: cursorX + item.EllipsisX + glyph.X,
							Y: top + item.Ascent, PenX: float32(cursorX + item.EllipsisX + float64(glyph.PenX)), Advance: glyph.Advance,
						})
					}
				}
				fragments = append(fragments, fragment)
			case inlineSegmentControl:
				borderBox := Rect{
					X:      cursorX + item.Margin.Left,
					Y:      top + item.Margin.Top,
					Width:  maxFloat(0, item.Width-item.Margin.Left-item.Margin.Right),
					Height: maxFloat(0, item.Height-item.Margin.Top-item.Margin.Bottom),
				}
				contentRect := Rect{
					X:      borderBox.X + item.Border.Left + item.Padding.Left,
					Y:      borderBox.Y + item.Border.Top + item.Padding.Top,
					Width:  maxFloat(0, borderBox.Width-item.Border.Left-item.Border.Right-item.Padding.Left-item.Padding.Right),
					Height: maxFloat(0, borderBox.Height-item.Border.Top-item.Border.Bottom-item.Padding.Top-item.Padding.Bottom),
				}
				var reusedText []TextFragment
				if len(controlFragments) < cap(controlFragments) {
					reusedText = controlFragments[:cap(controlFragments)][len(controlFragments)].TextFragments
				}
				textFragments := layoutControlTextFragments(item.Node, item.Style, contentRect, line, options.Face, options.Context, options.StyleMap, reusedText)
				controlFragments = append(controlFragments, ControlFragment{
					Node:           item.Node,
					Rect:           borderBox,
					Content:        contentRect,
					Padding:        item.Padding,
					Border:         item.Border,
					Style:          item.Style,
					Line:           line,
					TextFragments:  textFragments,
					ImageFragments: layoutControlImageFragments(item.Node, contentRect, line, options.StyleMap, options.Context, textFragments),
				})
			}
			cursorX += item.Width
		}
		penY += lineHeight - startTrim - endTrim
		maxY = math.Max(maxY, penY)
		line++
		currentWidth = 0
		lineItemsUsed = max(lineItemsUsed, len(currentLine))
		currentLine = currentLine[:0]
		previousMarginBottom = 0
		updateLineBounds(lineHeightBasis)
	}
	fitFloatLine := func(width, height float64) {
		if !htmlfeatures.Float {
			return
		}
		updateLineBounds(height)
		if len(currentLine) != 0 || options.Context == nil {
			return
		}
		for {
			_, available, next := options.Context.floatContext.bounds(options.OriginX, penY, options.Width, height)
			if width <= available || math.IsInf(next, 1) {
				break
			}
			penY = next
		}
		updateLineBounds(height)
	}
	for _, segment := range segments {
		if segment.Node != nil {
			for child := nextTextFlowBox(options.FlowBoxes, options.InlineBoxes, &flowBoxIndex, segment.Node.Order); child != nil; child = nextTextFlowBox(options.FlowBoxes, options.InlineBoxes, &flowBoxIndex, segment.Node.Order) {
				if !isFloated(child) {
					flushLine()
				}
				layoutTextFlowBox(child, options.OriginX, options.Width, options.FlowHeight, options.AbsoluteContaining, options.Face, options.StyleMap, options.Context, &penY, &maxY, &previousMarginBottom, currentWidth, lineHeightBasis)
				updateLineBounds(lineHeightBasis)
			}
		}
		if segment.Kind == inlineSegmentBox {
			bounds := segment.Box.FlowMarginBox
			if bounds.Width <= 0 || bounds.Height <= 0 {
				continue
			}
			fitFloatLine(bounds.Width, bounds.Height)
			if currentWidth > 0 && currentWidth+bounds.Width > lineWidth {
				flushLine()
				fitFloatLine(bounds.Width, bounds.Height)
			}
			ascent := bounds.Height
			if segment.Style.Display.Keyword == "inline-flex" {
				ascent = firstBoxBaseline(segment.Box) - bounds.Y
			} else if segment.Style.Display.Keyword == "inline-block" {
				ascent = lastBoxBaseline(segment.Box) - bounds.Y
			}
			currentLine = append(currentLine, lineItem{Kind: inlineSegmentBox, Node: segment.Node, Style: segment.Style, Box: segment.Box, Width: bounds.Width, Height: bounds.Height, Ascent: ascent, Descent: bounds.Height - ascent})
			currentWidth += bounds.Width
			prevEndedWithSpace = false
			continue
		}
		if segment.Kind == inlineSegmentImage {
			width, height := constrainedInlineImageSize(segment.Node, segment.Style, options.Width, options.Context)
			if width <= 0 || height <= 0 {
				continue
			}
			margin := resolveEdges(segment.Style.Margin, options.Width)
			width += margin.Left + margin.Right
			height += margin.Top + margin.Bottom
			ascent := height
			if segment.Style.VerticalAlign.Keyword == "middle" {
				parent, _ := options.StyleMap.Get(segment.Node.Parent)
				if face := fontForStyle(options.Face, parent, options.Context); face != nil && face.Head.UnitsPerEm > 0 {
					// CSS 2.2: center the margin box on the parent's baseline
					// plus half its x-height (upwards in font coordinates).
					xHeight := float64(face.XHeight()) * parent.FontSize.LengthPx / float64(face.Head.UnitsPerEm)
					ascent = (height + xHeight) / 2
				}
			}
			fitFloatLine(width, height)
			if currentWidth > 0 && currentWidth+width > lineWidth {
				flushLine()
				fitFloatLine(width, height)
			}
			currentLine = append(currentLine, lineItem{Kind: inlineSegmentImage, Node: segment.Node, Style: segment.Style, Width: width, Height: height, Ascent: ascent, Descent: height - ascent, Margin: margin})
			currentWidth += width
			prevEndedWithSpace = false
			continue
		}
		if segment.Kind == inlineSegmentControl {
			item, ok := newControlLineItem(segment.Node, segment.Style, options.Face, options.Context, options.StyleMap, options.Width)
			if !ok {
				continue
			}
			fitFloatLine(item.Width, item.Height)
			if currentWidth > 0 && currentWidth+item.Width > lineWidth {
				flushLine()
				fitFloatLine(item.Width, item.Height)
			}
			currentLine = append(currentLine, item)
			currentWidth += item.Width
			prevEndedWithSpace = false
			continue
		}

		face := fontForStyle(options.Face, segment.Style, options.Context)
		if face == nil {
			continue
		}
		fontSize := segment.Style.FontSize.LengthPx
		if fontSize <= 0 {
			fontSize = 16
		}
		segmentLineHeight := UsedLineHeight(segment.Style, face)
		fontAscent := float64(face.Hhea.Ascent) * (fontSize / float64(face.Head.UnitsPerEm))
		fontDescent := math.Abs(float64(face.Hhea.Descent)) * (fontSize / float64(face.Head.UnitsPerEm))
		// CSS line boxes retain half-leading even when the requested line-height
		// is smaller than the font's natural metrics.
		leading := segmentLineHeight - (fontAscent + fontDescent)
		ascent := fontAscent + leading/2
		descent := fontDescent + leading/2
		if segment.Node != nil && segment.Node.Type == uinode.ElementNode && segment.Node.Data == "select" {
			// A select is a single-line control even when its current value
			// contains CJK text. Keep it as one visual so the widget state sync
			// cannot duplicate the full label across rune fragments.
			glyphs, width, err := shapeToken(face, textToken{Text: segment.Text}, fontSize, segment.Style.LetterSpacing.LengthPx, options.Context)
			if err != nil {
				return nil, nil, nil, nil, 0, err
			}
			if width == 0 {
				continue
			}
			currentLine = append(currentLine, lineItem{Kind: inlineSegmentText, Node: segment.Node, Style: segment.Style, IsPlaceholder: segment.IsPlaceholder, Text: segment.Text, Glyphs: glyphs, Width: width, Height: segmentLineHeight, Ascent: ascent, Descent: descent})
			currentWidth += width
			prevEndedWithSpace = false
			continue
		}
		mode := whiteSpaceMode(segment.Style, segment.PreserveWhitespace)
		breakAll := segment.Style.WordBreak.Keyword == "break-all"
		breakWord := segment.Style.OverflowWrap.Keyword == "break-word" || segment.Style.OverflowWrap.Keyword == "anywhere"
		tokens := textTokens(segment.Text, mode, prevEndedWithSpace, breakAll)
		allowsWrap := whiteSpaceAllowsWrap(mode)
		for token := range tokens {
			if len(currentLine) == 0 && options.Context != nil {
				// Flushed fragments own their glyphs. A token split across soft
				// wraps stays live until the next token begins.
				options.Context.shapeGlyphs = options.Context.shapeGlyphs[:0]
			}
			if token.IsBreak {
				if len(currentLine) == 0 {
					penY += segmentLineHeight
					maxY = math.Max(maxY, penY)
					line++
					currentWidth = 0
					prevEndedWithSpace = true
					previousMarginBottom = 0
					continue
				}
				flushLine()
				prevEndedWithSpace = true
				continue
			}
			if token.IsTab {
				_, spaceWidth, err := shapeToken(face, textToken{Text: " "}, fontSize, segment.Style.LetterSpacing.LengthPx, options.Context)
				if err != nil {
					return nil, nil, nil, nil, 0, err
				}
				interval := tabStopWidth(segment.Style.TabSize, spaceWidth)
				width := tabAdvance(currentWidth, interval)
				if allowsWrap && currentWidth > 0 && currentWidth+width > lineWidth+0.01 {
					flushLine()
					width = tabAdvance(currentWidth, interval)
				}
				if width > 0 {
					currentLine = append(currentLine, lineItem{
						Kind: inlineSegmentText, Node: segment.Node, Style: segment.Style, IsPlaceholder: segment.IsPlaceholder, Width: width,
						Height: segmentLineHeight, Ascent: ascent, Descent: descent,
					})
					currentWidth += width
				}
				prevEndedWithSpace = true
				continue
			}
			glyphs, width, err := shapeToken(face, token, fontSize, segment.Style.LetterSpacing.LengthPx, options.Context)
			if err != nil {
				return nil, nil, nil, nil, 0, err
			}
			if width == 0 {
				prevEndedWithSpace = token.IsSpace
				continue
			}
			if allowsWrap {
				fitFloatLine(width, segmentLineHeight)
			}
			if allowsWrap && currentWidth > 0 && currentWidth+width > lineWidth+0.01 && !token.IsSpace {
				flushLine()
				fitFloatLine(width, segmentLineHeight)
			}
			// overflow-wrap: break-word — hard-break tokens that cannot fit a
			// line of their own (CSS Text §5.5).
			if allowsWrap && breakWord && !token.IsSpace && width > lineWidth+0.01 && len(glyphs) > 1 {
				remainingText := token.Text
				for len(glyphs) > 0 {
					fit, runWidth := fitGlyphRun(glyphs, lineWidth-currentWidth)
					run := glyphs[:fit]
					var text string
					text, remainingText = splitGlyphRunText(remainingText, run)
					currentLine = append(currentLine, lineItem{Kind: inlineSegmentText, Node: segment.Node, Style: segment.Style, IsPlaceholder: segment.IsPlaceholder, Text: text, Glyphs: run, GlyphOffset: run[0].X, Width: runWidth, Height: segmentLineHeight, Ascent: ascent, Descent: descent})
					currentWidth += runWidth
					glyphs = glyphs[fit:]
					if len(glyphs) > 0 {
						flushLine()
					}
				}
				prevEndedWithSpace = false
				continue
			}
			currentLine = append(currentLine, lineItem{Kind: inlineSegmentText, Node: segment.Node, Style: segment.Style, IsPlaceholder: segment.IsPlaceholder, Text: token.Text, Glyphs: glyphs, Width: width, Height: segmentLineHeight, Ascent: ascent, Descent: descent})
			currentWidth += width
			prevEndedWithSpace = token.IsSpace
		}
	}
	lastLine = true
	flushLine()
	for child := nextTextFlowBox(options.FlowBoxes, options.InlineBoxes, &flowBoxIndex, ^uint32(0)); child != nil; child = nextTextFlowBox(options.FlowBoxes, options.InlineBoxes, &flowBoxIndex, ^uint32(0)) {
		layoutTextFlowBox(child, options.OriginX, options.Width, options.FlowHeight, options.AbsoluteContaining, options.Face, options.StyleMap, options.Context, &penY, &maxY, &previousMarginBottom, 0, lineHeightBasis)
	}
	centerControlText := options.Node.Data == "button" || options.Node.Data == "input" || options.Node.Data == "select"
	if centerControlText && len(fragments) > 0 && options.ContentHeight > 0 {
		lineHeight := penY - options.OriginY
		// Center single-line controls even when the font's line box overflows
		// the content box or the control has block display.
		offset := (options.ContentHeight - lineHeight) * 0.5
		for index := range fragments {
			fragments[index].Rect.Y += offset
			for glyph := range fragments[index].Glyphs {
				fragments[index].Glyphs[glyph].Y += offset
			}
		}
	}

	if len(fragments) == 0 {
		if len(imageFragments) == 0 && len(controlFragments) == 0 && len(inlineBoxFragments) == 0 && maxY == options.OriginY {
			clear(options.InlineBoxFragments)
			return nil, nil, nil, nil, 0, nil
		}
	}
	if maxY == options.OriginY {
		if len(fragments) > 0 {
			last := fragments[len(fragments)-1]
			maxY = last.Rect.Y + last.Rect.Height
		} else if len(controlFragments) > 0 {
			last := controlFragments[len(controlFragments)-1]
			maxY = last.Rect.Y + last.Rect.Height
		} else if len(imageFragments) > 0 {
			last := imageFragments[len(imageFragments)-1]
			maxY = last.Rect.Y + last.Rect.Height
		} else {
			last := inlineBoxFragments[len(inlineBoxFragments)-1]
			maxY = last.Rect.Y + last.Rect.Height
		}
	}
	clearLayoutTail(options.InlineBoxFragments, len(inlineBoxFragments))
	return fragments, imageFragments, controlFragments, inlineBoxFragments, maxY - options.OriginY, nil
}

func nextTextFlowBox(boxes []*Box, inlineBoxes map[*uinode.Node]*Box, index *int, before uint32) *Box {
	for *index < len(boxes) {
		child := boxes[*index]
		if child == nil || inlineBoxForNode(inlineBoxes, child.Node) != nil || isAbsolutePositioned(child) {
			*index++
			continue
		}
		if child.Node != nil && child.Node.Order >= before {
			return nil
		}
		*index++
		return child
	}
	return nil
}

func layoutTextFlowBox(child *Box, originX, width, flowHeight float64, absoluteContaining Rect, face *font.Face, styles style.Map, ctx *layoutContext, penY, maxY, previousMarginBottom *float64, inlineWidth, inlineHeight float64) {
	if isFloated(child) && ctx != nil && ctx.floatContext != nil {
		layoutFloat(child, originX, width, *penY, flowHeight, inlineWidth, inlineHeight, absoluteContaining, face, styles, ctx)
		return
	}
	if ctx != nil && ctx.hasFloatAreas() {
		cleared := ctx.floatContext.clearance(*penY, child.Style.Clear.Keyword)
		if cleared != *penY {
			*previousMarginBottom = 0
			*penY = cleared
		}
		ctx.uncached++
		defer func() { ctx.uncached-- }()
	}
	childMarginTop := resolveLength(child.Style.Margin.Top, width)
	if child.Style.Margin.Top.Kind == style.ValueAuto {
		childMarginTop = 0
	}
	collapse := min(*previousMarginBottom, childMarginTop)
	containing := Rect{X: originX, Y: *penY - collapse, Width: width, Height: flowHeight}
	if ctx != nil && ctx.hasFloatAreas() && establishesFloatContext(child) {
		minimum, _ := tableCellIntrinsicWidths(child, face, styles, ctx)
		if style.IsLength(child.Style.Width) {
			minimum = borderBoxDimension(child.Style.Width, width, computedHorizontalBoxExtras(child.Style, width), isBorderBox(child.Style))
		}
		for {
			left, available, next := ctx.floatContext.bounds(originX, containing.Y, width, maxFloat(inlineHeight, 1))
			if minimum <= available || math.IsInf(next, 1) {
				containing.X, containing.Width = left, available
				break
			}
			containing.Y = next
		}
	}
	layoutBlock(child, containing, absoluteContaining, face, styles, ctx)
	*penY = child.FlowMarginBox.Y + child.FlowMarginBox.Height
	*maxY = math.Max(*maxY, *penY)
	*previousMarginBottom = child.Margin.Bottom
}

type inlineBoxFragment struct {
	Box  *Box
	Rect Rect
}

type lineItem struct {
	Node          *uinode.Node
	Style         *style.ComputedStyle
	Box           *Box
	Text          string
	Glyphs        []shapedGlyph
	Ellipsis      []shapedGlyph // Read-only shaped cache entry, emitted after the prefix.
	Margin        Edges
	Border        Edges
	Padding       Edges
	EllipsisX     float64
	Height        float64
	Ascent        float64
	Descent       float64
	Width         float64
	GlyphOffset   float64 // Read-only subruns keep their original shaping coordinates.
	Kind          inlineSegmentKind
	IsPlaceholder bool
}

type inlineSegmentKind uint8

const (
	inlineSegmentText inlineSegmentKind = iota
	inlineSegmentImage
	inlineSegmentControl
	inlineSegmentBox
)

type inlineSegment struct {
	Node               *uinode.Node
	Style              *style.ComputedStyle
	Box                *Box
	Text               string
	Kind               inlineSegmentKind
	PreserveWhitespace bool
	IsPlaceholder      bool
}

func collectInlineSegmentsWithIndex(node *uinode.Node, styles style.Map, ctx *layoutContext, index map[*uinode.Node]*Box) []inlineSegment {
	if ctx == nil {
		var segments []inlineSegment
		appendInlineRootSegments(&segments, node, styles, index)
		return segments
	}
	ctx.inlineSegments = ctx.inlineSegments[:0]
	appendInlineRootSegments(&ctx.inlineSegments, node, styles, index)
	ctx.retention[1].Record(len(ctx.inlineSegments))
	return ctx.inlineSegments
}

func appendInlineRootSegments(segments *[]inlineSegment, node *uinode.Node, styles style.Map, inlineBoxes map[*uinode.Node]*Box) {
	// Buttons contain styled flow content; unlike input/select labels their
	// descendants retain independent paint styles, including visibility.
	if node != nil && node.Type == uinode.ElementNode && node.Data == "button" {
		for _, child := range node.Children {
			collectSegmentsInto(segments, child, styles, inlineBoxes)
		}
		return
	}
	computed, ok := styles.Get(node)
	if !ok || !shouldInlineRenderControl(node, computed) {
		appendInlineSegments(segments, node, styles, inlineBoxes)
		return
	}
	control, ok := syntheticControlText(node)
	if !ok {
		return
	}

	*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentText, Text: control.Text, PreserveWhitespace: control.PreserveWhitespace, IsPlaceholder: control.IsPlaceholder})
}

func appendInlineSegments(segments *[]inlineSegment, node *uinode.Node, styles style.Map, inlineBoxes map[*uinode.Node]*Box) {
	if node == nil {
		return
	}
	if computed, ok := styles.Get(node); ok {
		if isDisplayNone(computed) {
			return
		}
		if computed.Display.Kind == style.ValueKeyword && computed.Display.Keyword == "contents" {
			for _, child := range node.Children {
				appendInlineSegments(segments, child, styles, inlineBoxes)
			}
			return
		}
	}
	if box := inlineBoxForNode(inlineBoxes, node); box != nil {
		computed, _ := styles.Get(node)
		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Box: box, Kind: inlineSegmentBox})
		return
	}
	if node.Type == uinode.TextNode {
		computed, ok := styles.Get(node)
		if ok {
			*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentText, Text: node.Data})
		}
		return
	}
	if computed, ok := styles.Get(node); ok && shouldInlineRenderControl(node, computed) {
		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentControl})
		return
	}
	if control, ok := syntheticControlText(node); ok {
		computed, hasStyle := styles.Get(node)
		if !hasStyle {
			return
		}

		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentText, Text: control.Text, PreserveWhitespace: control.PreserveWhitespace, IsPlaceholder: control.IsPlaceholder})
		return
	}
	for _, child := range node.Children {
		collectSegmentsInto(segments, child, styles, inlineBoxes)
	}
}

func collectSegmentsInto(segments *[]inlineSegment, node *uinode.Node, styles style.Map, inlineBoxes map[*uinode.Node]*Box) {
	if node == nil {
		return
	}
	computed, ok := styles.Get(node)
	if !ok {
		return
	}
	if isDisplayNone(computed) {
		return
	}
	if computed.Display.Kind == style.ValueKeyword && computed.Display.Keyword == "contents" {
		for _, child := range node.Children {
			collectSegmentsInto(segments, child, styles, inlineBoxes)
		}
		return
	}
	if box := inlineBoxForNode(inlineBoxes, node); box != nil {
		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Box: box, Kind: inlineSegmentBox})
		return
	}
	if node.Type == uinode.TextNode {
		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentText, Text: node.Data})
		return
	}
	if node.Type == uinode.ElementNode && node.Data == "img" && !isLayoutContainerDisplay(computed.Display.Keyword) {
		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentImage})
		return
	}
	if shouldInlineRenderControl(node, computed) {
		*segments = append(*segments, inlineSegment{Node: node, Style: computed, Kind: inlineSegmentControl})
		return
	}
	if node.Type == uinode.ElementNode && isLayoutContainerDisplay(computed.Display.Keyword) {
		return
	}
	for _, child := range node.Children {
		collectSegmentsInto(segments, child, styles, inlineBoxes)
	}
}

func inlineBoxForNode(boxes map[*uinode.Node]*Box, node *uinode.Node) *Box {
	return boxes[node]
}

type controlText struct {
	Text               string
	IsPlaceholder      bool
	PreserveWhitespace bool
}

func syntheticControlText(node *uinode.Node) (controlText, bool) {
	if node == nil || node.Type != uinode.ElementNode {
		return controlText{}, false
	}

	switch node.Data {
	case "button":
		return controlText{Text: strings.TrimSpace(descendantText(node))}, true
	case "input":
		if isCheckboxInputNode(node) {
			if _, checked := node.Attr("checked"); checked {
				return controlText{Text: "✓"}, true
			}
			return controlText{}, true
		}
		if isRadioInputNode(node) {
			return controlText{}, true
		}
		if isHiddenInputNode(node) {
			return controlText{}, true
		}
		if isButtonInputNode(node) {
			if value, ok := node.Attr("value"); ok && strings.TrimSpace(value) != "" {
				return controlText{Text: value}, true
			}
			if isInputTypeNode(node, "submit") {
				return controlText{Text: "Submit"}, true
			}
			if isInputTypeNode(node, "reset") {
				return controlText{Text: "Reset"}, true
			}
			return controlText{}, true
		}
		if isPasswordInputNode(node) {
			if value, ok := node.Attr("value"); ok && value != "" {
				return controlText{Text: strings.Repeat("•", utf8.RuneCountInString(value))}, true
			}
			if placeholder, ok := node.Attr("placeholder"); ok && placeholder != "" {
				return controlText{Text: placeholder, IsPlaceholder: true}, true
			}
			return controlText{}, true
		}
		if value, ok := node.Attr("value"); ok && value != "" {
			return controlText{Text: value, PreserveWhitespace: true}, true
		}
		if placeholder, ok := node.Attr("placeholder"); ok && placeholder != "" {
			return controlText{Text: placeholder, IsPlaceholder: true}, true
		}
		return controlText{}, true
	case "select":
		return controlText{Text: selectedOptionText(node)}, true
	case "textarea":
		text := descendantText(node)
		if text != "" {
			return controlText{Text: text, PreserveWhitespace: true}, true
		}
		if placeholder, ok := node.Attr("placeholder"); ok && placeholder != "" {
			return controlText{Text: placeholder, IsPlaceholder: true, PreserveWhitespace: true}, true
		}
		return controlText{}, true
	default:
		return controlText{}, false
	}
}

func layoutControlImageFragments(node *uinode.Node, content Rect, line int, styles style.Map, ctx *layoutContext, textFragments []TextFragment) []ImageFragment {
	if node == nil || content.Width <= 0 || content.Height <= 0 {
		return nil
	}
	images := appendControlImageFragments(nil, node, styles, content.Width, ctx)
	computed, _ := styles.Get(node)
	isFlex := computed.Display.Kind == style.ValueKeyword && isFlexDisplay(computed.Display.Keyword)
	if len(images) == 0 && !isFlex {
		return nil
	}
	gap := 0.0
	if isFlex {
		gap = resolveLength(computed.ColumnGap, content.Width)
		if gap < 0 {
			gap = 0
		}
	}
	totalTextWidth := 0.0
	for _, fragment := range textFragments {
		totalTextWidth += fragment.Rect.Width
	}
	totalWidth := totalTextWidth
	if len(images) > 0 {
		if len(images) > 1 {
			totalWidth += gap * float64(len(images)-1)
		}
		if totalTextWidth > 0 {
			totalWidth += gap
		}
		for _, image := range images {
			totalWidth += image.Rect.Width
		}
	}
	maxHeight := 0.0
	for _, image := range images {
		if image.Rect.Height > maxHeight {
			maxHeight = image.Rect.Height
		}
	}
	startX := content.X
	if isFlex {
		switch computed.JustifyContent.Keyword {
		case "center":
			startX += maxFloat(content.Width-totalWidth, 0) * .5
		case "flex-end":
			startX += maxFloat(content.Width-totalWidth, 0)
		}
	} else if len(textFragments) > 0 {
		startX = textFragments[0].Rect.X - gap
		for _, image := range images {
			startX -= image.Rect.Width
		}
		if startX < content.X {
			startX = content.X
		}
	}
	startY := content.Y + maxFloat(content.Height-maxHeight, 0)*.5
	textX := startX
	for index := range images {
		images[index].Rect.X = startX
		images[index].Rect.Y = startY + (maxHeight-images[index].Rect.Height)*.5
		images[index].Line = line
		startX += images[index].Rect.Width + gap
	}
	if isFlex && len(textFragments) > 0 {
		textX = startX
		if len(images) == 0 {
			textX = startX
		}
		shiftTextFragments(textFragments, textX-textFragments[0].Rect.X)
	}
	return images
}

func shiftTextFragments(fragments []TextFragment, dx float64) {
	if dx == 0 {
		return
	}
	for index := range fragments {
		fragments[index].Rect.X += dx
		for glyphIndex := range fragments[index].Glyphs {
			fragments[index].Glyphs[glyphIndex].X += dx
			fragments[index].Glyphs[glyphIndex].PenX += float32(dx)
		}
	}
}

func appendControlImageFragments(images []ImageFragment, node *uinode.Node, styles style.Map, containingWidth float64, ctx *layoutContext) []ImageFragment {
	if node == nil {
		return images
	}
	for _, child := range node.Children {
		if child == nil || child.Type != uinode.ElementNode {
			continue
		}
		computed, ok := styles.Get(child)
		if !ok || computed.Display.Kind == style.ValueKeyword && computed.Display.Keyword == "none" {
			continue
		}
		if child.Data == "img" {
			width, height := constrainedInlineImageSize(child, computed, containingWidth, ctx)
			if width > 0 && height > 0 {
				images = append(images, ImageFragment{Node: child, Style: computed, Rect: Rect{Width: width, Height: height}})
			}
			continue
		}
		if child.Data == "button" || child.Data == "input" || child.Data == "select" {
			continue
		}
		images = appendControlImageFragments(images, child, styles, containingWidth, ctx)
	}
	return images
}

func shouldInlineRenderControl(node *uinode.Node, computed *style.ComputedStyle) bool {
	return element.IsWidgetControl(node) && !isBlockLevelDisplay(computed.Display.Keyword)
}

func isDisplayNone(computed *style.ComputedStyle) bool {
	return computed.Display.Kind == style.ValueKeyword && computed.Display.Keyword == "none"
}

func newControlLineItem(node *uinode.Node, computed *style.ComputedStyle, face *font.Face, ctx *layoutContext, styles style.Map, base float64) (lineItem, bool) {
	temp := &Box{
		Node:    node,
		Style:   computed,
		Margin:  resolveEdges(computed.Margin, base),
		Padding: resolveEdges(computed.Padding, base),
		Border:  resolveBorderEdges(computed.BorderWidth, computed.BorderStyle, base),
	}
	borderBoxWidth, borderBoxHeight := intrinsicControlSize(temp, face, ctx, styles, !style.IsLength(computed.Width))
	if style.IsLength(computed.Width) {
		borderBoxWidth = borderBoxDimension(computed.Width, base, horizontalBoxExtras(temp.Padding, temp.Border), isBorderBox(computed))
	}
	if style.IsLength(computed.Height) {
		borderBoxHeight = borderBoxDimension(computed.Height, base, verticalBoxExtras(temp.Padding, temp.Border), isBorderBox(computed))
	}
	if borderBoxWidth <= 0 || borderBoxHeight <= 0 {
		return lineItem{}, false
	}
	outerWidth := temp.Margin.Left + borderBoxWidth + temp.Margin.Right
	outerHeight := temp.Margin.Top + borderBoxHeight + temp.Margin.Bottom
	return lineItem{
		Kind:    inlineSegmentControl,
		Node:    node,
		Style:   computed,
		Width:   outerWidth,
		Height:  outerHeight,
		Ascent:  temp.Margin.Top + borderBoxHeight,
		Descent: temp.Margin.Bottom,
		Margin:  temp.Margin,
		Padding: temp.Padding,
		Border:  temp.Border,
	}, true
}

type controlToken struct {
	text   string
	glyphs []shapedGlyph
	width  float64
}

func layoutControlTextFragments(node *uinode.Node, computed *style.ComputedStyle, content Rect, line int, face *font.Face, ctx *layoutContext, styles style.Map, reuse []TextFragment) []TextFragment {
	if node != nil && node.Data == "button" {
		retained := Box{TextFragments: reuse}
		fragments, _, _, _, _, err := layoutText(TextLayoutOptions{
			Reuse: &retained, Node: node, Face: face, Context: ctx, StyleMap: styles,
			Width: content.Width, OriginX: content.X, OriginY: content.Y, ContentHeight: content.Height,
		})
		if err != nil && ctx != nil {
			ctx.err = err
		}
		for index := range fragments {
			fragments[index].Line += line
		}
		return fragments
	}
	face = fontForStyle(face, computed, ctx)
	if face == nil || content.Width <= 0 || content.Height <= 0 {
		return nil
	}
	text, ok := syntheticControlText(node)
	if !ok || strings.TrimSpace(text.Text) == "" {
		return nil
	}
	fontSize := computed.FontSize.LengthPx
	if fontSize <= 0 {
		fontSize = 16
	}
	lineHeight := UsedLineHeight(computed, face)
	fontAscent := float64(face.Hhea.Ascent) * (fontSize / float64(face.Head.UnitsPerEm))
	fontDescent := math.Abs(float64(face.Hhea.Descent)) * (fontSize / float64(face.Head.UnitsPerEm))
	leading := lineHeight - (fontAscent + fontDescent)
	ascent := fontAscent + leading/2
	descent := fontDescent + leading/2
	textTop := content.Y
	if node != nil && node.Data != "textarea" {
		textTop += (content.Height - lineHeight) / 2
	}
	var shaped []controlToken
	if ctx != nil {
		shaped = ctx.controlTokens[:0]
		defer func() {
			ctx.retention[2].Record(len(shaped))
			clear(shaped)
			ctx.controlTokens = shaped[:0]
		}()
	}
	totalWidth := 0.0
	availableWidth := content.Width
	indent := resolveLength(computed.TextIndent, content.Width)
	if indent < 0 {
		indent = 0
	}
	if indent > availableWidth {
		indent = availableWidth
	}
	availableWidth -= indent
	if node != nil && node.Data == "select" {
		// A select displays one current value. CJK tokenization normally splits
		// each rune into a separate fragment, but keeping those fragments would
		// let the widget sync replace every one with the complete label.
		glyphs, width, err := shapeToken(face, textToken{Text: text.Text}, fontSize, computed.LetterSpacing.LengthPx, ctx)
		if err != nil || width == 0 {
			return nil
		}
		shaped = append(shaped, controlToken{text: text.Text, glyphs: glyphs, width: width})
		totalWidth = width
	} else {
		mode := whiteSpaceMode(computed, text.PreserveWhitespace)
		breakAll := computed.WordBreak.Keyword == "break-all"
		tokens := textTokens(text.Text, mode, false, breakAll)
		allowsWrap := whiteSpaceAllowsWrap(mode)
		lineWidth := 0.0
		for token := range tokens {
			if token.IsBreak {
				if !allowsWrap {
					break
				}
				lineWidth = 0
				continue
			}
			if token.IsTab {
				_, spaceWidth, err := shapeToken(face, textToken{Text: " "}, fontSize, computed.LetterSpacing.LengthPx, ctx)
				if err != nil {
					return nil
				}
				width := tabAdvance(lineWidth, tabStopWidth(computed.TabSize, spaceWidth))
				if width > 0 {
					shaped = append(shaped, controlToken{width: width})
					totalWidth += width
					lineWidth += width
				}
				continue
			}
			glyphs, width, err := shapeToken(face, token, fontSize, computed.LetterSpacing.LengthPx, ctx)
			if err != nil || width == 0 {
				continue
			}
			if allowsWrap && len(shaped) > 0 && totalWidth+width > availableWidth && !token.IsSpace {
				break
			}
			shaped = append(shaped, controlToken{text: token.Text, glyphs: glyphs, width: width})
			totalWidth += width
			lineWidth += width
		}
	}
	cursorX := content.X + indent
	if computed.TextAlign.Kind == style.ValueKeyword {
		switch computed.TextAlign.Keyword {
		case "center":
			offset := (availableWidth - totalWidth) / 2
			if offset > 0 {
				cursorX += offset
			}
		case "right":
			offset := availableWidth - totalWidth
			if offset > 0 {
				cursorX += offset
			}
		}
	}
	fragments := reuse[:0]
	for _, token := range shaped {
		fragment := TextFragment{
			Node:          node,
			Text:          token.text,
			Style:         computed,
			IsPlaceholder: text.IsPlaceholder,
			Line:          line,
			Rect:          Rect{X: cursorX, Y: textTop, Width: token.width, Height: ascent + descent},
		}
		if len(fragments) < cap(fragments) {
			fragment.Glyphs = fragments[:cap(fragments)][len(fragments)].Glyphs[:0]
		}
		for _, glyph := range token.glyphs {
			fragment.Glyphs = append(fragment.Glyphs, GlyphFragment{
				Rune:    glyph.Rune,
				X:       cursorX + glyph.X,
				Y:       textTop + ascent,
				PenX:    float32(cursorX + float64(glyph.PenX)),
				Advance: glyph.Advance,
			})
		}
		fragments = append(fragments, fragment)
		cursorX += token.width
	}
	clearLayoutTail(reuse, len(fragments))
	return scrollTextInputTextFragmentsIntoView(node, content, fragments)
}

func selectedOptionText(node *uinode.Node) string {
	if !htmlfeatures.Select {
		return ""
	}
	if selected := selectedOption(node); selected != nil {
		return strings.TrimSpace(descendantText(selected))
	}
	return ""
}

// Render live selectedness, including an empty or disabled selected option.
// The DOM owns default selection and dirtyness; layout must not pick a fallback.
func selectedOption(node *uinode.Node) *uinode.Node {
	if node == nil {
		return nil
	}
	for _, child := range node.Children {
		if child == nil || child.Type != uinode.ElementNode {
			continue
		}
		if child.Data == "option" {
			if element.IsChecked(child) {
				return child
			}
			continue
		}
		if selected := selectedOption(child); selected != nil {
			return selected
		}
	}
	return nil
}

func descendantText(node *uinode.Node) string {
	if node == nil {
		return ""
	}
	if node.Type == uinode.TextNode {
		return node.Data
	}
	var first string
	var builder strings.Builder
	appendDescendantText(&builder, &first, node)
	if builder.Len() == 0 {
		return first
	}
	return builder.String()
}

func appendDescendantText(builder *strings.Builder, first *string, node *uinode.Node) {
	if node == nil {
		return
	}
	if node.Type == uinode.TextNode {
		if node.Data == "" {
			return
		}
		// Borrow the first immutable text string, even through nested wrappers.
		// Allocate owned storage only when another nonempty text node appears.
		if *first == "" {
			*first = node.Data
			return
		}
		if builder.Len() == 0 {
			builder.Grow(len(*first) + len(node.Data))
			builder.WriteString(*first)
		}
		builder.WriteString(node.Data)
		return
	}
	for _, child := range node.Children {
		appendDescendantText(builder, first, child)
	}
}

func isCheckboxInputNode(node *uinode.Node) bool {
	return isInputTypeNode(node, "checkbox")
}

func isRadioInputNode(node *uinode.Node) bool {
	return isInputTypeNode(node, "radio")
}

func isPasswordInputNode(node *uinode.Node) bool {
	return isInputTypeNode(node, "password")
}

func isButtonInputNode(node *uinode.Node) bool {
	return isInputTypeNode(node, "button") || isInputTypeNode(node, "submit") || isInputTypeNode(node, "reset")
}

func isHiddenInputNode(node *uinode.Node) bool {
	return isInputTypeNode(node, "hidden")
}

func isChoiceInputNode(node *uinode.Node) bool {
	return isCheckboxInputNode(node) || isRadioInputNode(node)
}

func isTextInputNode(node *uinode.Node) bool {
	if node == nil || node.Type != uinode.ElementNode || node.Data != "input" {
		return false
	}
	return !isChoiceInputNode(node) && !isButtonInputNode(node) && !isHiddenInputNode(node)
}

func isInputTypeNode(node *uinode.Node, inputType string) bool {
	return element.HasInputType(node, inputType)
}

func whiteSpaceMode(computed *style.ComputedStyle, preserveWhitespace bool) string {
	if computed.WhiteSpace.Kind == style.ValueKeyword && computed.WhiteSpace.Keyword != "" {
		if preserveWhitespace && (computed.WhiteSpace.Keyword == "normal" || computed.WhiteSpace.Keyword == "nowrap") {
			return "pre"
		}
		return computed.WhiteSpace.Keyword
	}
	if preserveWhitespace {
		return "pre-wrap"
	}
	return "normal"
}

func glyphRunText(glyphs []shapedGlyph) string {
	var builder strings.Builder
	for _, glyph := range glyphs {
		builder.WriteRune(glyph.Rune)
	}
	return builder.String()
}

func splitGlyphRunText(text string, glyphs []shapedGlyph) (string, string) {
	end := 0
	valid := true
	for range glyphs {
		r, size := utf8.DecodeRuneInString(text[end:])
		valid = valid && (r != utf8.RuneError || size != 1)
		end += size
	}
	if valid {
		return text[:end], text[end:]
	}
	return glyphRunText(glyphs), text[end:]
}

func ellipsisRunText(glyphs []shapedGlyph, previous string) string {
	remaining := previous
	bytes := len("…")
	for _, glyph := range glyphs {
		r, size := utf8.DecodeRuneInString(remaining)
		if len(remaining) != 0 && r == glyph.Rune {
			remaining = remaining[size:]
		} else {
			remaining = ""
		}
		bytes += utf8.RuneLen(glyph.Rune)
	}
	if remaining == "…" {
		return previous
	}
	var builder strings.Builder
	builder.Grow(bytes)
	for _, glyph := range glyphs {
		builder.WriteRune(glyph.Rune)
	}
	builder.WriteRune('…')
	return builder.String()
}

// fitGlyphRun returns a leading run's glyph count and advance in one pass;
// at least one glyph is always admitted.
func fitGlyphRun(glyphs []shapedGlyph, available float64) (int, float64) {
	advance := 0.0
	count := 0
	for _, glyph := range glyphs {
		if count > 0 && advance+glyph.Advance > available+0.01 {
			break
		}
		advance += glyph.Advance
		count++
	}
	return count, advance
}

func whiteSpaceAllowsWrap(mode string) bool {
	return mode != "nowrap" && mode != "pre"
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana)
}

type shapedGlyph struct {
	Rune    rune
	PenX    float32
	X       float64
	Advance float64
}

// Shaping depends only on font identity, token text, and font size, so the
// results are cached process-wide: layout rebuilds (typing, hover changes)
// would otherwise re-shape the same tokens every frame. Faces are identified
// by weak identity: metric patching (for synthesized bold) makes content-based
// keys unsafe. Weak identities cannot alias a new face at a recycled address
// and do not keep a font or its file mapping alive. Only short tokens
// are retained; cache keys clone their text so a token cannot pin a whole
// source-file backing string.
type textShapeKey struct {
	face              weak.Pointer[font.Face]
	text              string
	fontSizeBits      uint64
	letterSpacingBits uint64
}

const (
	textShapeCacheLimit      = 8192
	textShapeCacheBytesLimit = 4 << 20
	textShapeCacheTokenLimit = 512
)

var textShapeCache = struct {
	entries map[textShapeKey]textShapeResult
	seed    maphash.Seed
	recent  [256]uint64
	bytes   int
	sync.Mutex
}{entries: make(map[textShapeKey]textShapeResult, 256), seed: maphash.MakeSeed()}

func shapeToken(face *font.Face, token textToken, fontSize, letterSpacing float64, ctx *layoutContext) ([]shapedGlyph, float64, error) {
	if face == nil || token.Text == "" {
		return nil, 0, nil
	}
	cacheable := len(token.Text) <= textShapeCacheTokenLimit
	var key textShapeKey
	if cacheable {
		key = textShapeKey{face: weak.Make(face), text: token.Text, fontSizeBits: math.Float64bits(fontSize), letterSpacingBits: math.Float64bits(letterSpacing)}
		textShapeCache.Lock()
		result, ok := textShapeCache.entries[key]
		if !ok && token.preformatted && ctx != nil {
			// One-off IDs in logs and code use the line workspace. Only a
			// repeated token earns a cloned key and an immutable glyph slice.
			// Fingerprints control admission; lookup always checks the full key.
			hash := maphash.String(textShapeCache.seed, token.Text)
			slot := &textShapeCache.recent[hash%uint64(len(textShapeCache.recent))]
			cacheable = *slot == hash
			*slot = hash
		}
		textShapeCache.Unlock()
		if ok {
			return result.glyphs, result.width, nil
		}
	}
	advance := 0.0
	count := utf8.RuneCountInString(token.Text)
	var glyphs []shapedGlyph
	if !cacheable && ctx != nil {
		// Uncached runs live until this layout returns. Reserve disjoint views
		// so later shaping and nested layout cannot overwrite a pending line.
		start := len(ctx.shapeGlyphs)
		ctx.shapeGlyphs = slices.Grow(ctx.shapeGlyphs, count)[:start+count]
		ctx.retention[3].Record(len(ctx.shapeGlyphs))
		glyphs = ctx.shapeGlyphs[start : start : start+count]
	} else {
		glyphs = make([]shapedGlyph, 0, count)
	}
	var previous uint16
	var previousFace *font.Face
	for _, r := range token.Text {
		if font.IsGlyphFormatControl(r) {
			glyphs = append(glyphs, shapedGlyph{Rune: r, X: advance, PenX: float32(advance)})
			continue
		}
		glyphFace, glyphID := face.ResolveGlyph(r)
		scale := fontSize / float64(glyphFace.Head.UnitsPerEm)
		if previousFace == glyphFace {
			adjustment := float64(glyphFace.GlyphKerning(previous, glyphID)) * scale
			advance += adjustment
			glyphs[len(glyphs)-1].Advance += adjustment
		}
		previous = glyphID
		previousFace = glyphFace
		metrics, err := glyphFace.HorizontalMetrics(glyphID)
		if err != nil {
			return nil, 0, errutil.Wrap("metrics for "+strconv.QuoteRune(rune(r))+": ", err)
		}
		glyphAdvance := float64(metrics.AdvanceWidth) * scale
		glyphs = append(glyphs, shapedGlyph{Rune: r, X: advance + float64(metrics.LeftSideBearing)*scale, PenX: float32(advance), Advance: glyphAdvance})
		advance += glyphAdvance + letterSpacing
	}
	if !cacheable {
		return glyphs, advance, nil
	}
	cacheKey := key
	cacheKey.text = strings.Clone(token.Text)
	entry := textShapeResult{glyphs: glyphs, width: advance, bytes: len(cacheKey.text) + len(glyphs)*32}
	if entry.bytes > textShapeCacheBytesLimit {
		return glyphs, advance, nil
	}
	textShapeCache.Lock()
	if previous, ok := textShapeCache.entries[cacheKey]; ok {
		textShapeCache.Unlock()
		return previous.glyphs, previous.width, nil
	}
	if len(textShapeCache.entries) >= textShapeCacheLimit || textShapeCache.bytes+entry.bytes > textShapeCacheBytesLimit {
		for key, previous := range textShapeCache.entries {
			if key.face.Value() == nil {
				delete(textShapeCache.entries, key)
				textShapeCache.bytes -= previous.bytes
			}
		}
	}
	if len(textShapeCache.entries) >= textShapeCacheLimit || textShapeCache.bytes+entry.bytes > textShapeCacheBytesLimit {
		textShapeCache.entries = make(map[textShapeKey]textShapeResult, 256)
		textShapeCache.bytes = 0
	}
	textShapeCache.entries[cacheKey] = entry
	textShapeCache.bytes += entry.bytes
	textShapeCache.Unlock()
	return glyphs, advance, nil
}

func fontForStyle(regular *font.Face, value *style.ComputedStyle, ctx *layoutContext) *font.Face {
	if ctx != nil && ctx.boldFace != nil && value.FontWeight.Kind == style.ValueNumber && value.FontWeight.Number >= 600 {
		regular = ctx.boldFace
	}
	if value.FontStyle != style.FontNormal {
		return regular.Italic()
	}
	return regular
}

// Width probes borrow the unused tail even when another layout has pending glyphs.
func tokenWidth(face *font.Face, token textToken, fontSize, letterSpacing float64, ctx *layoutContext) (float64, error) {
	start := 0
	if ctx != nil {
		start = len(ctx.shapeGlyphs)
	}
	_, width, err := shapeToken(face, token, fontSize, letterSpacing, ctx)
	if ctx != nil {
		ctx.shapeGlyphs = ctx.shapeGlyphs[:start]
	}
	return width, err
}

func measureTextWidth(face *font.Face, text string, fontSize, letterSpacing float64, ctx *layoutContext) float64 {
	if face == nil || fontSize <= 0 || text == "" {
		return 0
	}
	if !strings.ContainsAny(text, "\r\n\t") {
		width, err := tokenWidth(face, textToken{Text: text}, fontSize, letterSpacing, ctx)
		if err != nil {
			return 0
		}
		return width
	}
	width := 0.0
	for token := range textTokens(text, "normal", false, false) {
		advance, err := tokenWidth(face, token, fontSize, letterSpacing, ctx)
		if err != nil {
			return 0
		}
		width += advance
	}
	return width
}

func measureIntrinsicTextWidth(face *font.Face, text string, fontSize float64, letterSpacing float64, mode string, tabSize style.Value, ctx *layoutContext) float64 {
	if mode != "pre" && mode != "pre-wrap" {
		return measureTextWidth(face, text, fontSize, letterSpacing, ctx)
	}

	maxWidth := 0.0
	lineWidth := 0.0
	for token := range textTokens(text, mode, false, false) {
		if token.IsBreak {
			if lineWidth > maxWidth {
				maxWidth = lineWidth
			}
			lineWidth = 0
			continue
		}
		if token.IsTab {
			spaceWidth, err := tokenWidth(face, textToken{Text: " "}, fontSize, letterSpacing, ctx)
			if err != nil {
				return 0
			}
			lineWidth += tabAdvance(lineWidth, tabStopWidth(tabSize, spaceWidth))
			continue
		}
		width, err := tokenWidth(face, token, fontSize, letterSpacing, ctx)
		if err != nil {
			return 0
		}
		lineWidth += width
	}
	if lineWidth > maxWidth {
		maxWidth = lineWidth
	}
	return maxWidth
}

func tabStopWidth(tabSize style.Value, spaceWidth float64) float64 {
	switch tabSize.Kind {
	case style.ValueNumber:
		return max(tabSize.Number*spaceWidth, 0)
	case style.ValueLengthPx:
		return max(tabSize.LengthPx, 0)
	case style.ValueLengthCalc:
		return max(tabSize.LengthPx, 0)
	default:
		return 8 * spaceWidth
	}
}

func tabAdvance(position, interval float64) float64 {
	if interval <= 0 {
		return 0
	}
	nextStop := math.Floor(max(position, 0)/interval+1e-12) + 1
	return max(nextStop*interval-position, 0)
}

func constrainedInlineImageSize(node *uinode.Node, computed *style.ComputedStyle, containingWidth float64, ctx *layoutContext) (float64, float64) {
	width, height := resolveInlineImageSize(node, computed, ctx)
	if width <= 0 || !style.IsLength(computed.MaxWidth) {
		return width, height
	}
	usedWidth := min(width, max(resolveLength(computed.MaxWidth, containingWidth), 0))
	if usedWidth < width && computed.Height.Kind == style.ValueAuto {
		height *= usedWidth / width
	}
	return usedWidth, height
}

func resolveInlineImageSize(node *uinode.Node, computed *style.ComputedStyle, ctx *layoutContext) (float64, float64) {
	if node == nil || node.Type != uinode.ElementNode || node.Data != "img" {
		return 0, 0
	}
	src, ok := node.Attr("src")
	if !ok || strings.TrimSpace(src) == "" {
		return 0, 0
	}
	intrinsicWidth, intrinsicHeight, ok := resourceImageSize(ctx, src)
	if !ok {
		// HTML image providers can resolve assets outside the engine resource
		// source. Explicit CSS or HTML dimensions are enough to lay out those
		// images before the provider supplies the texture.
		return resolveImageSize(node, computed.Width, computed.Height, 0, 0, 0, 0)
	}
	width, height := resolveImageSize(node, computed.Width, computed.Height, intrinsicWidth, intrinsicHeight, intrinsicWidth, intrinsicHeight)
	return width, height
}

func resourceImageSize(ctx *layoutContext, source string) (float64, float64, bool) {
	if !htmlfeatures.ImageSize {
		return 0, 0, false
	}
	if ctx != nil {
		if size, ok := ctx.imageSizes[source]; ok {
			return size.width, size.height, size.valid
		}
	}
	width, height, err := resource.Size(source)
	result := imageSizeResult{width: width, height: height, valid: err == nil}
	if ctx != nil {
		if ctx.imageSizes == nil {
			ctx.imageSizes = make(map[string]imageSizeResult)
		}
		ctx.imageSizes[source] = result
	}
	return result.width, result.height, result.valid
}

func resolveImageSize(node *uinode.Node, usedWidth, usedHeight style.Value, intrinsicWidth, intrinsicHeight, widthBase, heightBase float64) (float64, float64) {
	width := resolveImageDimensionAttr(node, "width")
	height := resolveImageDimensionAttr(node, "height")
	if style.IsLength(usedWidth) {
		width = resolveLength(usedWidth, widthBase)
	}
	if style.IsLength(usedHeight) {
		height = resolveLength(usedHeight, heightBase)
	}
	if width <= 0 {
		width = intrinsicWidth
	}
	if height <= 0 {
		height = intrinsicHeight
	}
	if intrinsicWidth > 0 && intrinsicHeight > 0 {
		if style.IsLength(usedWidth) && !style.IsLength(usedHeight) {
			height = width * intrinsicHeight / intrinsicWidth
		}
		if style.IsLength(usedHeight) && !style.IsLength(usedWidth) {
			width = height * intrinsicWidth / intrinsicHeight
		}
		if width <= 0 {
			width = height * intrinsicWidth / intrinsicHeight
		}
		if height <= 0 {
			height = width * intrinsicHeight / intrinsicWidth
		}
	}
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	return width, height
}

func resolveImageDimensionAttr(node *uinode.Node, name string) float64 {
	if node == nil {
		return 0
	}
	raw, ok := node.Attr(name)
	if !ok {
		return 0
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}
