package scene

import (
	"math"
	"sort"
	"unicode/utf8"
)

// TextLineCount2D returns the number of visual lines without allocating.
func TextLineCount2D(text *Text2D) int {
	if text == nil || !text.ensureMeasuredLayout() {
		return 0
	}
	return len(text.lines)
}

// TextLineRange2D exposes byte offsets and geometry of one cached visual line.
func TextLineRange2D(text *Text2D, index int) (start, end int, rect TextRangeRect2D, ok bool) {
	if text == nil || !text.ensureMeasuredLayout() || index < 0 || index >= len(text.lines) {
		return 0, 0, TextRangeRect2D{}, false
	}
	line := text.lines[index]
	return line.start, line.end, TextRangeRect2D{X: line.x, Y: line.y, Width: line.width, Height: line.height}, true
}

// MeasureTextMinimumWidth2D returns the widest unbreakable word in word-wrap
// mode, or the widest explicit line in other wrap modes.
func MeasureTextMinimumWidth2D(text *Text2D) (float32, bool) {
	if text == nil || text.Text().TrimSpaceEmpty() || !text.ensureFace() {
		return 0, false
	}
	value := text.Text()
	objects := text.validInlineObjects()
	advance := textAdvance2D{previous: -1}
	minimum := float32(0)
	cursor := value.Cursor(0, value.Len())
	for cursor.Offset() < value.Len() {
		position := cursor.Offset()
		character, size := cursor.DecodeRune()
		for len(objects) > 0 && objects[0].Start < position {
			objects = objects[1:]
		}
		if character == '\n' || text.WrapMode == TextWrapWords && (character == ' ' || character == '\t' || character == '\r') {
			minimum = max(minimum, advance.width)
			advance = textAdvance2D{previous: -1}
		} else if len(objects) > 0 && objects[0].Start == position {
			advance.add(text.face, character, &objects[0], text.LetterSpacing, text.TabWidth)
			size = objects[0].End - position
			objects = objects[1:]
		} else {
			advance.add(text.face, character, nil, text.LetterSpacing, text.TabWidth)
		}
		cursor.Advance(size)
	}
	return max(minimum, advance.width), true
}

// MeasureTextLineOffsets2D writes prefix widths for sorted UTF-8 byte offsets
// in a single pass. Callers supply storage so repeated measurements allocate
// nothing, including lines with many highlighted ranges.
func MeasureTextLineOffsets2D(text *Text2D, value string, offsets []int, widths []float32) bool {
	if text == nil || len(widths) < len(offsets) || !text.ensureMeasuredLayout() || text.face == nil {
		return false
	}
	advance := textAdvance2D{previous: -1}
	index := 0
	for slot, offset := range offsets {
		if offset < index || offset > len(value) {
			return false
		}
		for index < offset {
			character, size := utf8.DecodeRuneInString(value[index:])
			if index+size > offset || character == '\n' {
				return false
			}
			advance.add(text.face, character, nil, text.LetterSpacing, text.TabWidth)
			index += size
		}
		widths[slot] = advance.width
	}
	return true
}

// MeasureTextRangeRects2D returns the ink and inline object bounds on each
// visual line intersecting the half-open UTF-8 byte range.
func MeasureTextRangeRects2D(text *Text2D, start, end int) ([]TextRangeRect2D, bool) {
	if text == nil || start < 0 || start >= end || end > text.Text().Len() || !text.ensureLayout() {
		return nil, false
	}
	glyph := sort.Search(len(text.glyphs), func(i int) bool { return int(text.glyphs[i].byteIndex) >= start })
	object := sort.Search(len(text.layoutObjects), func(i int) bool { return text.layoutObjects[i].End > start })
	first := sort.Search(len(text.lines), func(i int) bool { return text.lines[i].end > start })
	if object < len(text.layoutObjects) {
		first = min(first, int(text.layoutObjects[object].line))
	}
	var rects []TextRangeRect2D
	for i := first; i < len(text.lines) && text.lines[i].start < end; i++ {
		line := text.lines[i]
		left, right := float32(math.MaxFloat32), float32(-math.MaxFloat32)
		for glyph < len(text.glyphs) && int(text.glyphs[glyph].line) == i && int(text.glyphs[glyph].byteIndex) < end {
			g := text.glyphs[glyph]
			left, right = min(left, g.x), max(right, g.x+g.logicalWidth)
			glyph++
		}
		for object < len(text.layoutObjects) && int(text.layoutObjects[object].line) == i && text.layoutObjects[object].Start < end {
			obj := text.layoutObjects[object]
			x := line.x + obj.x
			left, right = min(left, x), max(right, x+obj.Width)
			object++
		}
		if right > left {
			rects = append(rects, TextRangeRect2D{X: left, Y: line.y, Width: right - left, Height: line.height})
		}
	}
	return rects, len(rects) > 0
}

// AppendTextUnderlineRects2D appends baseline-aligned underline segments for a
// byte range on one visual line, leaving gaps around ink crossing the underline.
// The returned bounds include those gaps. Reusing dst avoids allocations.
func AppendTextUnderlineRects2D(dst []TextRangeRect2D, text *Text2D, lineIndex, start, end int, thickness float32) ([]TextRangeRect2D, TextRangeRect2D, bool) {
	if text == nil || thickness <= 0 || !text.ensureMeasuredLayout() || text.face == nil || lineIndex < 0 || lineIndex >= len(text.lines) {
		return dst, TextRangeRect2D{}, false
	}
	line := text.lines[lineIndex]
	start, end = max(start, line.start), min(end, line.end)
	if start >= end {
		return dst, TextRangeRect2D{}, false
	}
	y := line.baseline + text.InkOffsetY + thickness
	pen, left, cursor := line.x, line.x, line.x
	previous, hasItem := rune(-1), false
	source := text.layoutValue.Cursor(line.start, end)
	for source.Offset() < end {
		index := source.Offset()
		character, size := source.DecodeRune()
		source.Advance(size)
		if character == '\r' {
			continue
		}
		if hasItem {
			pen += text.LetterSpacing
		}
		if previous >= 0 && character != '\t' {
			pen += fixed26_6ToFloat32(text.face.Kern(previous, character))
		}
		if index == start {
			left, cursor = pen, pen
		}
		if character == '\t' {
			pen += textTabAdvance(pen-line.x, text.TabWidth)
			previous, hasItem = -1, true
			continue
		}
		ink, advance, ok := text.face.GlyphBounds(character)
		if index >= start && ok && !ink.Empty() && float32(ink.Min.Y) <= thickness*2 && float32(ink.Max.Y) > thickness {
			gapLeft, gapRight := pen+float32(ink.Min.X)-thickness, pen+float32(ink.Max.X)+thickness
			if gapLeft > cursor {
				dst = append(dst, TextRangeRect2D{X: cursor, Y: y, Width: gapLeft - cursor, Height: thickness})
			}
			cursor = max(cursor, gapRight)
		}
		pen += fixed26_6ToFloat32(advance)
		previous, hasItem = character, true
	}
	if pen > cursor {
		dst = append(dst, TextRangeRect2D{X: cursor, Y: y, Width: pen - cursor, Height: thickness})
	}
	return dst, TextRangeRect2D{X: left, Y: y, Width: pen - left, Height: thickness}, true
}
