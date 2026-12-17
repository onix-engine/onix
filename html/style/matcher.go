package style

import (
	"iter"
	"strings"
	"sync"
	"weak"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	uinode "github.com/onix-engine/onix/scene/node"
)

type compiledStylesheet struct {
	byID      map[string][]compiledSelectorRef
	byClass   map[string][]compiledSelectorRef
	byTag     map[string][]compiledSelectorRef
	keyframes map[string]compiledKeyframeGroup
	universal []compiledSelectorRef
	// Parallel to stylesheet.Rules: declarations with normalized property
	// names and pre-parsed rule conditions, prepared once per stylesheet
	// instead of per matched node.
	declarations     [][]preparedDeclaration
	conditions       [][]compiledCondition
	documentMutation bool
	siblingMutation  bool
}

type compiledKeyframeGroup struct {
	definitions []compiledKeyframes
	properties  AnimatedProperties
}

type compiledKeyframes struct {
	frames     *css.Keyframes
	conditions []compiledCondition
}

type preparedDeclaration struct {
	parsed    *preparedValue
	value     string
	order     cascadePropertyOrder
	important bool
	inline    bool
	wide      wideKeyword
}

func prepareDeclarations(declarations []css.Declaration) []preparedDeclaration {
	prepared := make([]preparedDeclaration, 0, len(declarations))
	for _, declaration := range declarations {
		property := strings.ToLower(strings.TrimSpace(declaration.Property))
		value := strings.TrimSpace(declaration.Value)
		if constant := declaration.Constant; constant != nil {
			if literal, ok := unpackConstant(constant); ok {
				entry := preparedDeclaration{order: lookupCascadeProperty(property), value: value, important: declaration.Important}
				entry.wide = classifyWideKeyword(value)
				entry.parsed = &preparedValue{value: literal}
				prepared = append(prepared, entry)
				continue
			}
		}
		if htmlfeatures.StaticCSS {
			order := lookupCascadeProperty(property)
			if deferredProperty(order.id) {
				prepared = append(prepared, preparedDeclaration{order: order, value: value, important: declaration.Important})
			}
			continue
		}
		if entry, ok := prepareDeclaration(property, value, declaration.Important); ok {
			prepared = append(prepared, entry)
		}
	}
	return prepared
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

type compiledSelectorRef struct {
	selector       css.Selector
	specificity    css.Specificity
	ruleIndex      int
	orderBase      int
	inputDependent bool
}

var compiledStylesheetCache struct {
	stylesheet weak.Pointer[css.Stylesheet]
	compiled   weak.Pointer[compiledStylesheet]
	sync.Mutex
}

// Stylesheets are immutable after parsing, so pointer identity is enough to
// cache the compiled matcher. This convenience cache owns neither object;
// retained documents keep their matcher alive through MutationCache.compiled.
func compiledMatcher(stylesheet *css.Stylesheet) *compiledStylesheet {
	if stylesheet == nil {
		return nil
	}
	compiledStylesheetCache.Lock()
	defer compiledStylesheetCache.Unlock()
	if compiledStylesheetCache.stylesheet.Value() == stylesheet {
		if compiled := compiledStylesheetCache.compiled.Value(); compiled != nil {
			return compiled
		}
	}
	compiled := compileStylesheet(stylesheet)
	compiledStylesheetCache.stylesheet = weak.Make(stylesheet)
	compiledStylesheetCache.compiled = weak.Make(compiled)
	return compiled
}

func compileStylesheet(stylesheet *css.Stylesheet) *compiledStylesheet {
	if stylesheet == nil {
		return nil
	}
	compiled := &compiledStylesheet{
		byID:    map[string][]compiledSelectorRef{},
		byClass: map[string][]compiledSelectorRef{},
		byTag:   map[string][]compiledSelectorRef{},
	}
	orderBase := 0
	for ruleIndex, rule := range stylesheet.Rules {
		for _, condition := range rule.Conditions {
			// Viewport changes invalidate media rules. Layout checks measured
			// containers after every update, including changes outside this branch.
			if condition.Kind != css.RuleConditionMedia && condition.Kind != css.RuleConditionContainer {
				compiled.documentMutation = true
			}
		}
		compiled.declarations = append(compiled.declarations, prepareDeclarations(rule.Declarations))
		compiled.conditions = append(compiled.conditions, compileRuleConditions(rule.Conditions))
		for _, selector := range rule.Selectors {
			analysis := selector.Analyze()
			compiled.documentMutation = compiled.documentMutation || analysis.DocumentMutation
			compiled.siblingMutation = compiled.siblingMutation || analysis.SiblingMutation
			ref := compiledSelectorRef{
				ruleIndex:      ruleIndex,
				selector:       selector,
				specificity:    analysis.Specificity,
				orderBase:      orderBase,
				inputDependent: analysis.InputDependent,
			}
			compiled.add(selector, ref)
			orderBase += len(rule.Declarations)
		}
	}
	if htmlfeatures.Motion && len(stylesheet.Keyframes) != 0 {
		compiled.keyframes = make(map[string]compiledKeyframeGroup, len(stylesheet.Keyframes))
		for index := range stylesheet.Keyframes {
			frames := &stylesheet.Keyframes[index]
			group := compiled.keyframes[frames.Name]
			group.definitions = append(group.definitions, compiledKeyframes{frames: frames, conditions: compileRuleConditions(frames.Conditions)})
			for _, frame := range frames.Frames {
				for _, declaration := range frame.Declarations {
					if !declaration.Important {
						group.properties |= AnimatedProperty(declaration.Property)
					}
				}
			}
			compiled.keyframes[frames.Name] = group
		}
	}
	return compiled
}

func (c *compiledStylesheet) add(selector css.Selector, ref compiledSelectorRef) {
	kind, key := selectorBucket(selector)
	switch kind {
	case selectorBucketID:
		c.byID[key] = append(c.byID[key], ref)
	case selectorBucketClass:
		c.byClass[key] = append(c.byClass[key], ref)
	case selectorBucketTag:
		c.byTag[key] = append(c.byTag[key], ref)
	default:
		c.universal = append(c.universal, ref)
	}
}

// Candidate order is irrelevant: cascadedValue includes source order. Stream
// the indexed buckets without a per-node copy, sort or retained candidate slice.
func (c *compiledStylesheet) candidates(node *uinode.Node) iter.Seq[compiledSelectorRef] {
	return func(yield func(compiledSelectorRef) bool) {
		if c == nil || node == nil || node.Type != uinode.ElementNode {
			return
		}
		if id, ok := node.Attr("id"); ok {
			for _, ref := range c.byID[id] {
				if !yield(ref) {
					return
				}
			}
		}
		for name := range css.ClassTokens(node.AttrValue("class")) {
			for _, ref := range c.byClass[name] {
				if !yield(ref) {
					return
				}
			}
		}
		for _, ref := range c.byTag[node.Data] {
			if !yield(ref) {
				return
			}
		}
		for _, ref := range c.universal {
			if !yield(ref) {
				return
			}
		}
	}
}

type selectorBucketKind uint8

const (
	selectorBucketUniversal selectorBucketKind = iota
	selectorBucketID
	selectorBucketClass
	selectorBucketTag
)

func selectorBucket(selector css.Selector) (selectorBucketKind, string) {
	if len(selector.Parts) == 0 {
		return selectorBucketUniversal, ""
	}
	part := selector.Parts[len(selector.Parts)-1]
	if part.ID != "" {
		return selectorBucketID, part.ID
	}
	if len(part.Classes) > 0 {
		return selectorBucketClass, part.Classes[0]
	}
	if part.Tag != "" && part.Tag != "*" {
		return selectorBucketTag, part.Tag
	}
	return selectorBucketUniversal, ""
}
