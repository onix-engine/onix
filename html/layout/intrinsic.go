package layout

import (
	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/html/style"
)

// intrinsicWidths returns the minimum and preferred border-box widths used by
// shrink-to-fit, table, flex and float layout. Margins belong to the caller.
func intrinsicWidths(box *Box, face *font.Face, styles style.Map, ctx *layoutContext) (float64, float64) {
	if isFlexContainer(box) {
		return flexIntrinsicWidths(box, face, styles, ctx)
	}
	scratch := box.ensureScratch()
	if scratch.layout == nil {
		scratch.layout = newLayoutContext()
	}
	if ctx != nil {
		scratch.layout.boldFace = ctx.boldFace
	}
	ctx = scratch.layout
	minimum, preferred, line := 0.0, 0.0, 0.0
	for _, segment := range collectInlineSegmentsWithIndex(box.Node, styles, ctx, nil) {
		if segment.Kind == inlineSegmentImage {
			width, _ := resolveInlineImageSize(segment.Node, segment.Style, ctx)
			minWidth := width
			if limit := segment.Style.MaxWidth; style.IsLength(limit) {
				// A cyclic percentage on a replaced element resolves against
				// zero for min-content and is indefinite for max-content.
				minWidth = min(width, max(style.ResolveLength(limit, 0), 0))
				if limit.Percent == 0 {
					width = minWidth
				}
			}
			minimum, line = max(minimum, minWidth), line+width
			continue
		}
		if segment.Kind == inlineSegmentControl {
			if item, ok := newControlLineItem(segment.Node, segment.Style, face, ctx, styles, 0); ok {
				minimum, line = max(minimum, item.Width), line+item.Width
			}
			continue
		}
		textFace := fontForStyle(face, segment.Style, ctx)
		for token := range textTokens(segment.Text, whiteSpaceMode(segment.Style, false), line == 0, segment.Style.WordBreak.Keyword == "break-all") {
			if token.IsBreak {
				preferred, line = max(preferred, line), 0
				continue
			}
			if token.IsTab {
				// Preserved tabs advance from the current line position, including
				// preceding syntax spans, just as they do during inline layout.
				spaceWidth, _ := tokenWidth(textFace, textToken{Text: " "}, segment.Style.FontSize.LengthPx, segment.Style.LetterSpacing.LengthPx, ctx)
				line += tabAdvance(line, tabStopWidth(segment.Style.TabSize, spaceWidth))
				continue
			}
			width, _ := tokenWidth(textFace, token, segment.Style.FontSize.LengthPx, segment.Style.LetterSpacing.LengthPx, ctx)
			line += width
			if !token.IsSpace {
				minimum = max(minimum, width)
			}
		}
	}
	preferred = max(preferred, line)
	if !whiteSpaceAllowsWrap(box.Style.WhiteSpace.Keyword) {
		minimum = preferred
	}
	// Inline collection stops at layout containers. Include their intrinsic
	// widths so a nested block (for example a tooltip's pre) also sizes its parent.
	for _, child := range box.Children {
		if isAbsolutePositioned(child) || !isLayoutContainerDisplay(child.Style.Display.Keyword) {
			continue
		}
		childMin, childPreferred := 0.0, 0.0
		if style.IsLength(child.Style.Width) {
			extra := computedHorizontalBoxExtras(child.Style, 0)
			childMin = contentDimension(child.Style.Width, 0, extra, isBorderBox(child.Style)) + extra
			childPreferred = childMin
		} else {
			childMin, childPreferred = intrinsicWidths(child, face, styles, ctx)
		}
		margin := resolveEdges(child.Style.Margin, 0)
		minimum = max(minimum, childMin+margin.Left+margin.Right)
		preferred = max(preferred, childPreferred+margin.Left+margin.Right)
	}
	extras := computedHorizontalBoxExtras(box.Style, 0)
	return minimum + extras, max(minimum, preferred) + extras
}
