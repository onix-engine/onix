//go:build ignore

package main

import (
	"bytes"
	"fmt"
	"go/format"
	"log"
	"os"
	"strings"
)

// Scalar fields are relative to ComputedStyle. Leave field empty for
// shorthands and properties with a dedicated representation.
type property struct {
	name, field, keywords string
	inherited             bool
}

// Within a group, the cascade compares weights then uses declaration order
// to break ties. Line-height resolves separately after the final font size.
var groups = [][]property{
	{
		{name: "font", inherited: true},
		{name: "font-size", field: "FontSize", inherited: true},
		{name: "font-family", field: "FontFamily", inherited: true},
		{name: "font-weight", field: "FontWeight", inherited: true},
		{name: "font-style", inherited: true},
	},
	{
		{name: "display", field: "Display", keywords: "none contents block inline inline-block flow-root flex inline-flex grid inline-grid list-item table inline-table table-caption table-column table-column-group table-row table-row-group table-header-group table-footer-group table-cell"},
		{name: "appearance", field: "Appearance", keywords: "auto none"},
		{name: "pointer-events", field: "PointerEvents", inherited: true},
		{name: "cursor", inherited: true},
		{name: "visibility", field: "Visibility", keywords: "visible hidden collapse", inherited: true},
	},
	{
		{name: "table-layout", field: "TableLayout", keywords: "auto fixed"},
		{name: "border-spacing", inherited: true},
		{name: "vertical-align", field: "VerticalAlign", keywords: "baseline top middle bottom"},
	},
	{
		{name: "flex"},
		{name: "flex-flow"},
		{name: "flex-direction", field: "FlexDirection", keywords: "row row-reverse column column-reverse"},
		{name: "flex-wrap", field: "FlexWrap", keywords: "nowrap wrap wrap-reverse"},
		{name: "flex-grow", field: "FlexGrow"},
		{name: "flex-shrink", field: "FlexShrink"},
		{name: "flex-basis", field: "FlexBasis"},
	},
	{
		{name: "grid-template-columns"},
		{name: "grid-template-rows"},
		{name: "grid-column"},
		{name: "grid-row"},
		{name: "grid-column-start"},
		{name: "grid-column-end"},
		{name: "grid-row-start"},
		{name: "grid-row-end"},
	},
	{
		{name: "justify-content", field: "JustifyContent", keywords: "flex-start flex-end start end center space-between space-around space-evenly"},
		{name: "justify-items", field: "JustifyItems", keywords: "stretch start end center"},
		{name: "justify-self", field: "JustifySelf", keywords: "auto stretch start end center"},
		{name: "align-items", field: "AlignItems", keywords: "stretch flex-start flex-end start end center baseline"},
		{name: "align-self", field: "AlignSelf", keywords: "auto stretch flex-start flex-end start end center baseline"},
		{name: "align-content", field: "AlignContent", keywords: "stretch flex-start flex-end start end center space-between space-around space-evenly"},
	},
	{{name: "order", field: "Order"}},
	{
		{name: "gap"},
		{name: "row-gap", field: "RowGap"},
		{name: "column-gap", field: "ColumnGap"},
	},
	{
		{name: "container"},
		{name: "container-type", field: "ContainerType", keywords: "normal inline-size size"},
		{name: "container-name"},
	},
	{
		{name: "position", field: "Position"},
		{name: "float", field: "Float", keywords: "none left right"},
		{name: "clear", field: "Clear", keywords: "none left right both"},
		{name: "z-index", field: "ZIndex"},
		{name: "opacity", field: "Opacity"},
		{name: "overflow"},
		{name: "overflow-x", field: "OverflowX", keywords: "visible hidden clip auto scroll"},
		{name: "overflow-y", field: "OverflowY", keywords: "visible hidden clip auto scroll"},
	},
	{
		{name: "transform"},
		{name: "transform-origin"},
		{name: "transition"},
		{name: "transition-property"},
		{name: "transition-duration"},
		{name: "transition-timing-function"},
		{name: "transition-delay"},
	},
	{
		{name: "animation"},
		{name: "animation-name"},
		{name: "animation-duration"},
		{name: "animation-timing-function"},
		{name: "animation-delay"},
		{name: "animation-iteration-count"},
		{name: "animation-direction"},
		{name: "animation-fill-mode"},
		{name: "animation-play-state"},
	},
	{
		{name: "scrollbar-width", field: "ScrollbarWidth"},
		{name: "scrollbar-color"},
		{name: "scrollbar-track-color"},
		{name: "scrollbar-thumb-color"},
		{name: "scrollbar-thumb-hover-color"},
	},
	{{name: "box-sizing", field: "BoxSizing", keywords: "content-box border-box"}},
	{
		{name: "width", field: "Width"},
		{name: "height", field: "Height"},
		{name: "min-width", field: "MinWidth"},
		{name: "min-height", field: "MinHeight"},
		{name: "max-width", field: "MaxWidth"},
		{name: "max-height", field: "MaxHeight"},
	},
	{
		{name: "margin"},
		{name: "margin-top", field: "Margin.Top"},
		{name: "margin-right", field: "Margin.Right"},
		{name: "margin-bottom", field: "Margin.Bottom"},
		{name: "margin-left", field: "Margin.Left"},
	},
	{
		{name: "padding"},
		{name: "padding-top", field: "Padding.Top"},
		{name: "padding-right", field: "Padding.Right"},
		{name: "padding-bottom", field: "Padding.Bottom"},
		{name: "padding-left", field: "Padding.Left"},
	},
	{
		{name: "border"},
		{name: "border-width"},
		{name: "border-style"},
		{name: "border-color"},
		{name: "border-top"},
		{name: "border-right"},
		{name: "border-bottom"},
		{name: "border-left"},
		{name: "border-top-style", field: "BorderStyle.Top", keywords: "none solid"},
		{name: "border-right-style", field: "BorderStyle.Right", keywords: "none solid"},
		{name: "border-bottom-style", field: "BorderStyle.Bottom", keywords: "none solid"},
		{name: "border-left-style", field: "BorderStyle.Left", keywords: "none solid"},
		{name: "border-top-width", field: "BorderWidth.Top"},
		{name: "border-right-width", field: "BorderWidth.Right"},
		{name: "border-bottom-width", field: "BorderWidth.Bottom"},
		{name: "border-left-width", field: "BorderWidth.Left"},
		{name: "border-top-color", field: "BorderColor.Top"},
		{name: "border-right-color", field: "BorderColor.Right"},
		{name: "border-bottom-color", field: "BorderColor.Bottom"},
		{name: "border-left-color", field: "BorderColor.Left"},
	},
	{
		{name: "border-radius"},
		{name: "border-top-left-radius"},
		{name: "border-top-right-radius"},
		{name: "border-bottom-right-radius"},
		{name: "border-bottom-left-radius"},
	},
	{{name: "box-shadow"}},
	{{name: "filter"}},
	{
		{name: "background"},
		{name: "background-color", field: "BackgroundColor"},
		{name: "background-image"},
		{name: "background-position"},
		{name: "background-repeat"},
		{name: "background-size"},
		{name: "background-origin"},
		{name: "background-clip"},
		{name: "background-attachment"},
	},
	{
		{name: "color", field: "Color", inherited: true},
		{name: "placeholder-color", field: "PlaceholderColor", inherited: true},
		{name: "text-align", field: "TextAlign", keywords: "left right center", inherited: true},
		{name: "text-box-trim", field: "TextBoxTrim", keywords: "none trim-start trim-end trim-both"},
		{name: "text-box-edge", field: "TextBoxEdge", inherited: true},
		{name: "text-decoration-line", field: "TextDecorationLine", keywords: "none line-through", inherited: true},
		{name: "text-indent", field: "TextIndent", inherited: true},
		{name: "letter-spacing", field: "LetterSpacing", inherited: true},
		{name: "tab-size", field: "TabSize", inherited: true},
		{name: "white-space", field: "WhiteSpace", keywords: "normal nowrap pre pre-wrap pre-line", inherited: true},
		{name: "word-break", field: "WordBreak", keywords: "normal break-all keep-all", inherited: true},
		{name: "overflow-wrap", field: "OverflowWrap", keywords: "normal break-word anywhere", inherited: true},
		{name: "word-wrap", field: "OverflowWrap", keywords: "normal break-word anywhere", inherited: true},
		{name: "text-overflow", field: "TextOverflow", keywords: "clip ellipsis", inherited: true},
		{name: "list-style-type", field: "ListStyleType", keywords: "disc circle square decimal decimal-leading-zero lower-alpha upper-alpha lower-latin upper-latin lower-roman upper-roman none", inherited: true},
	},
	{
		{name: "inset"},
		{name: "top", field: "Top"},
		{name: "right", field: "Right"},
		{name: "bottom", field: "Bottom"},
		{name: "left", field: "Left"},
	},
	{
		{name: "object-fit", field: "ObjectFit", keywords: "fill contain cover none scale-down"},
		{name: "object-position"},
	},
	{{name: "line-height", inherited: true}},
}

func main() {
	var ids, names, offsets, entries, fields, inherited, keywords, ranges bytes.Buffer
	// Share identical lists and emit two byte offsets per property.
	spans := make(map[string][2]int)
	keywordCount := 0
	fmt.Fprintln(&offsets, "0, 0,") // Both the invalid name and the first name start at zero.
	var occupied [256]bool
	seen := make(map[string]bool)
	var offset, longest int
	for group, properties := range groups {
		var joined strings.Builder
		for _, p := range properties {
			name := p.name
			joined.WriteString(name)
			if seen[name] {
				log.Fatalf("duplicate property %q", name)
			}
			// Reserve IDs for propertyInvalid and propertyCount.
			if len(seen) == len(occupied)-2 {
				log.Fatal("property IDs exceed uint8")
			}
			seen[name] = true
			id := "property"
			for part := range strings.SplitSeq(name, "-") {
				id += strings.ToUpper(part[:1]) + part[1:]
			}
			fmt.Fprintln(&ids, id)
			if p.inherited {
				fmt.Fprintf(&inherited, "%s: true,\n", id)
			}
			if p.field != "" {
				fmt.Fprintf(&fields, "case %s: return &computed.%s\n", id, p.field)
			}
			if p.keywords != "" {
				if p.field == "" {
					log.Fatalf("keyword property %q needs a scalar field", name)
				}
				span, ok := spans[p.keywords]
				if !ok {
					start := keywordCount
					for keyword := range strings.FieldsSeq(p.keywords) {
						fmt.Fprintf(&keywords, "%q, ", keyword)
						keywordCount++
					}
					fmt.Fprintln(&keywords)
					span = [2]int{start, keywordCount}
					spans[p.keywords] = span
				}
				fmt.Fprintf(&ranges, "%s: {%d, %d},\n", id, span[0], span[1])
			}
			offset += len(name)
			fmt.Fprintf(&offsets, "%d, ", offset)
			longest = max(longest, len(name))

			// Same low byte of FNV-1a as lookupCascadeProperty.
			var bucket uint8
			for i := range len(name) {
				bucket = (bucket ^ name[i]) * 147
			}
			for occupied[bucket] {
				bucket++
			}
			occupied[bucket] = true
			fmt.Fprintf(&entries, "%d: {%s, %d},\n", bucket, id, group)
		}
		fmt.Fprintf(&names, "%q +\n", joined.String())
		fmt.Fprintln(&offsets)
	}
	if keywordCount > 255 {
		log.Fatal("keyword offsets exceed uint8")
	}
	source := fmt.Sprintf(`// Code generated by gen_properties.go; DO NOT EDIT.

package style

const (
    propertyInvalid propertyID = iota
    %s
    propertyCount
)

const maxPropertyNameLen = %d
const propertyNames = %s

var propertyNameOffsets = [propertyCount+1]uint16{
%s
}

var cascadePropertyBuckets = [256]cascadePropertyOrder{
%s
}

var inheritedProperties = [propertyCount]bool{
%s
}

var keywordValues = [...]string{
%s
}

var propertyKeywords = [propertyCount]struct{ start, end uint8 }{
%s
}

func compiledValueField(computed *ComputedStyle, property propertyID) *Value {
    switch property {
    %s
    }
    return nil
}
`, &ids, longest, strings.TrimSuffix(names.String(), " +\n"), &offsets, &entries, &inherited, &keywords, &ranges, &fields)
	formatted, err := format.Source([]byte(source))
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("properties_generated.go", formatted, 0o644); err != nil {
		log.Fatal(err)
	}
}
