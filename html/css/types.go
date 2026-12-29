package css

import (
	"strconv"
	"strings"

	uinode "github.com/onix-engine/onix/scene/node"
)

type Stylesheet struct {
	Rules     []Rule
	Keyframes []Keyframes
}

type Keyframes struct {
	Name       string
	Frames     []Keyframe
	Conditions []RuleCondition
}

type Keyframe struct {
	Offsets      []float64
	Declarations []Declaration
}

type RuleConditionKind int

const (
	RuleConditionMedia RuleConditionKind = iota
	RuleConditionContainer
)

type Rule struct {
	Selectors    []Selector
	Declarations []Declaration
	Conditions   []RuleCondition
}

// Constant stores a context-independent scalar from a packaged stylesheet.
// Magnitude holds the numeric component for the encoded value kind.
type Constant struct {
	Keyword   string
	Magnitude float64
	Color     [4]byte
	Kind      uint8
}

type Declaration struct {
	Constant  *Constant
	Property  string
	Value     string
	Important bool
}

type RuleCondition struct {
	Prelude string
	Kind    RuleConditionKind
}

type Selector struct {
	Parts []CompoundSelector
}

type combinator uint8

const (
	combinatorDescendant combinator = iota
	combinatorChild
	combinatorAdjacent
	combinatorSibling
)

type PseudoClass struct {
	Name      string
	Value     string
	Selectors []Selector
	NthA      int
	NthB      int
	NthParsed bool
}

// AttributeSelector matches an element that has the named content attribute.
type AttributeSelector struct {
	Name            string
	Operator        string
	Value           string
	CaseInsensitive bool
}

type CompoundSelector struct {
	Tag           string
	ID            string
	Classes       []string
	Attributes    []AttributeSelector
	PseudoClasses []PseudoClass
	Combinator    combinator
}

type Specificity struct {
	ID    int
	Class int
	Tag   int
}

type State struct {
	Focused      *uinode.Node
	Hovered      *uinode.Node
	Active       *uinode.Node
	FocusVisible bool
}

// CSS serializes the stylesheet explicitly. Runtime stylesheets can be
// inspected through reflection without linking the CSS writer via fmt.Stringer.
func (s Stylesheet) CSS() string {
	var b strings.Builder
	// Estimate from the first rule without another traversal. Bound the
	// estimate in case the first rule is much larger than the others.
	if len(s.Rules) > 0 {
		first := &s.Rules[0]
		b.Grow(len(s.Rules) * min(128, 8+8*len(first.Selectors)+16*len(first.Declarations)))
	}
	s.writeCSS(&b)
	return b.String()
}

func (s Stylesheet) writeCSS(b *strings.Builder) {
	for i, rule := range s.Rules {
		if i > 0 {
			b.WriteByte('\n')
		}
		count := writeConditions(b, rule.Conditions)
		rule.writeCSS(b)
		for range count {
			b.WriteString(" }")
		}
	}
	for _, k := range s.Keyframes {
		b.WriteByte('\n')
		count := writeConditions(b, k.Conditions)
		k.writeCSS(b)
		for range count {
			b.WriteString(" }")
		}
	}
}

func writeConditions(b *strings.Builder, conditions []RuleCondition) int {
	count := 0
	for _, condition := range conditions {
		switch condition.Kind {
		case RuleConditionMedia:
			b.WriteString("@media ")
		case RuleConditionContainer:
			b.WriteString("@container ")
		default:
			continue
		}
		b.WriteString(condition.Prelude)
		b.WriteString(" { ")
		count++
	}
	return count
}

func (k Keyframes) CSS() string {
	var b strings.Builder
	k.writeCSS(&b)
	return b.String()
}

func (k Keyframes) writeCSS(b *strings.Builder) {
	var buf [32]byte
	b.WriteString("@keyframes ")
	b.Write(strconv.AppendQuote(buf[:0], k.Name))
	b.WriteString(" {")
	for _, frame := range k.Frames {
		for i, offset := range frame.Offsets {
			if i > 0 {
				b.WriteString(", ")
			}
			b.Write(strconv.AppendFloat(buf[:0], offset*100, 'g', -1, 64))
			b.WriteByte('%')
		}
		b.WriteString(" {")
		for _, declaration := range frame.Declarations {
			declaration.writeCSS(b)
			b.WriteByte(';')
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
}

func (d Declaration) writeCSS(b *strings.Builder) {
	b.WriteString(d.Property)
	b.WriteString(": ")
	b.WriteString(d.Value)
	if d.Important {
		b.WriteString(" !important")
	}
}

// ScopeStylesheet parses CSS and adds className to each selector subject.
// The resulting stylesheet keeps media and container conditions intact.
func ScopeStylesheet(input, className string) (string, error) {
	stylesheet, err := Parse(input)
	if err != nil {
		return "", err
	}
	size := len(input)
	for ruleIndex := range stylesheet.Rules {
		size += len(stylesheet.Rules[ruleIndex].Selectors) * (len(className) + 1)
		for selectorIndex := range stylesheet.Rules[ruleIndex].Selectors {
			scopeSelector(&stylesheet.Rules[ruleIndex].Selectors[selectorIndex], className)
		}
	}
	var b strings.Builder
	b.Grow(size)
	stylesheet.writeCSS(&b)
	return b.String(), nil
}

func scopeSelector(selector *Selector, className string) {
	if selector == nil || className == "" {
		return
	}
	// Every element in a component carries the scope class. Constrain the
	// selector's subject only, so document ancestors such as body/html remain
	// valid and functional pseudo-classes keep their authored meaning.
	part := &selector.Parts[len(selector.Parts)-1]
	for _, existing := range part.Classes {
		if existing == className {
			return
		}
	}
	part.Classes = append(part.Classes, className)
}

func (r Rule) CSS() string {
	var b strings.Builder
	r.writeCSS(&b)
	return b.String()
}

func (r Rule) writeCSS(b *strings.Builder) {
	writeSelectors(b, r.Selectors)
	b.WriteString(" { ")
	for i, declaration := range r.Declarations {
		if i > 0 {
			b.WriteString("; ")
		}
		declaration.writeCSS(b)
	}
	b.WriteString("; }")
}

func writeSelectors(b *strings.Builder, selectors []Selector) {
	for i, selector := range selectors {
		if i > 0 {
			b.WriteString(", ")
		}
		selector.writeCSS(b)
	}
}

func (s Selector) CSS() string {
	var b strings.Builder
	s.writeCSS(&b)
	return b.String()
}

func (s Selector) writeCSS(builder *strings.Builder) {
	for index, part := range s.Parts {
		if index > 0 {
			if part.Combinator == combinatorChild {
				builder.WriteString(" > ")
			} else if part.Combinator == combinatorAdjacent {
				builder.WriteString(" + ")
			} else if part.Combinator == combinatorSibling {
				builder.WriteString(" ~ ")
			} else {
				builder.WriteByte(' ')
			}
		}
		part.writeCSS(builder)
	}
}

func (c CompoundSelector) CSS() string {
	var b strings.Builder
	c.writeCSS(&b)
	return b.String()
}

func (c CompoundSelector) writeCSS(builder *strings.Builder) {
	if c.Tag != "" {
		builder.WriteString(c.Tag)
	}
	if c.ID != "" {
		builder.WriteByte('#')
		builder.WriteString(c.ID)
	}
	for _, className := range c.Classes {
		builder.WriteByte('.')
		builder.WriteString(className)
	}
	for _, attribute := range c.Attributes {
		builder.WriteByte('[')
		builder.WriteString(attribute.Name)
		if attribute.Operator != "" {
			builder.WriteString(attribute.Operator)
			builder.WriteByte('"')
			builder.WriteString(attribute.Value)
			builder.WriteByte('"')
			if attribute.CaseInsensitive {
				builder.WriteString(" i")
			}
		}
		builder.WriteByte(']')
	}
	for _, pseudoClass := range c.PseudoClasses {
		builder.WriteByte(':')
		builder.WriteString(pseudoClass.Name)
		if pseudoClass.Value != "" || len(pseudoClass.Selectors) > 0 {
			builder.WriteByte('(')
			if len(pseudoClass.Selectors) > 0 {
				writeSelectors(builder, pseudoClass.Selectors)
			} else {
				builder.WriteString(pseudoClass.Value)
			}
			builder.WriteByte(')')
		}
	}
}
