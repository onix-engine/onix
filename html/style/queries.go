package style

import (
	"math"
	"strings"

	"github.com/onix-engine/onix/html/css"
	uinode "github.com/onix-engine/onix/scene/node"
)

// compiledCondition is a rule condition (media or container query) parsed
// once per stylesheet instead of re-parsing the prelude string for every
// matched node.
type compiledCondition struct {
	// container name filter plus the AND-ed feature clauses.
	containerName string
	// media alternatives are evaluated as OR.
	media            []compiledQueryAlternative
	containerClauses []compiledQueryClause
	kind             css.RuleConditionKind
	// never marks conditions with an unknown kind: the original matcher
	// rejects them, so the rule can never match.
	never bool
}

// HasContainerQueries reports whether a stylesheet contains rules whose
// result depends on a laid-out ancestor. Callers can use it to avoid a second
// style/layout pass for ordinary media-only documents.
func HasContainerQueries(stylesheet *css.Stylesheet) bool {
	compiled := compiledMatcher(stylesheet)
	if compiled == nil {
		return false
	}
	for _, conditions := range compiled.conditions {
		for _, condition := range conditions {
			if condition.kind == css.RuleConditionContainer {
				return true
			}
		}
	}
	return false
}

// ViewportAffectsStyles reports whether resizing can change the cascade or
// animation endpoints. Relative lengths only depend on their own viewport axis.
func ViewportAffectsStyles(root *uinode.Node, sheet *css.Stylesheet, before, after Viewport) bool {
	width, height := before.Width != after.Width, before.Height != after.Height
	usesViewport := func(value string) bool {
		for i := 1; i < len(value); i++ {
			if value[i-1] != 'v' && value[i-1] != 'V' {
				continue
			}
			unit := value[i] | 0x20
			if width && unit == 'w' || height && unit == 'h' {
				return true
			}
		}
		return false
	}
	mediaChanged := func(conditions []compiledCondition) bool {
		for _, condition := range conditions {
			if condition.kind == css.RuleConditionMedia && condition.matchesMedia(before) != condition.matchesMedia(after) {
				return true
			}
		}
		return false
	}
	if compiled := compiledMatcher(sheet); compiled != nil {
		for i, rule := range sheet.Rules {
			if mediaChanged(compiled.conditions[i]) {
				return true
			}
			for _, declaration := range rule.Declarations {
				if usesViewport(declaration.Value) {
					return true
				}
			}
		}
		for _, frames := range compiled.keyframes {
			for _, definition := range frames.definitions {
				if mediaChanged(definition.conditions) {
					return true
				}
				for _, frame := range definition.frames.Frames {
					for _, declaration := range frame.Declarations {
						if usesViewport(declaration.Value) {
							return true
						}
					}
				}
			}
		}
	}
	var visit func(*uinode.Node) bool
	visit = func(node *uinode.Node) bool {
		if inline, ok := node.Attr("style"); ok && usesViewport(inline) {
			return true
		}
		for _, child := range node.Children {
			if child != nil && visit(child) {
				return true
			}
		}
		return false
	}
	return root != nil && visit(root)
}

type compiledQueryAlternative struct {
	clauses []compiledQueryClause
	negated bool
	// matchesAll marks bodies that match unconditionally ("", "all", "screen").
	matchesAll bool
}

type queryFeatureKind uint8

const (
	queryFeatureUnknown queryFeatureKind = iota
	queryFeatureWidth
	queryFeatureHeight
	queryFeatureAspectRatio
	queryFeatureOrientation
)

type queryCompareOp uint8

const (
	queryCompareEqual queryCompareOp = iota
	queryCompareMin
	queryCompareMax
)

// compiledQueryClause is one parenthesized feature such as "(min-width: 768px)"
// with the numeric value already parsed. The zero kind is an always-false
// clause, which is how unknown or unparseable features evaluated before.
type compiledQueryClause struct {
	value       float64
	requirement containerRequirement
	kind        queryFeatureKind
	op          queryCompareOp
	portrait    bool
}

func (c *compiledQueryClause) matches(width, height float64) bool {
	switch c.kind {
	case queryFeatureWidth:
		return c.compare(width)
	case queryFeatureHeight:
		return c.compare(height)
	case queryFeatureAspectRatio:
		return c.compare(aspectRatio(width, height))
	case queryFeatureOrientation:
		if c.portrait {
			return height >= width
		}
		return width >= height
	default:
		return false
	}
}

func (c *compiledQueryClause) compare(actual float64) bool {
	switch c.op {
	case queryCompareMin:
		return actual+0.01 >= c.value
	case queryCompareMax:
		return actual <= c.value+0.01
	default:
		return math.Abs(actual-c.value) < 0.01
	}
}

func compileRuleConditions(conditions []css.RuleCondition) []compiledCondition {
	if len(conditions) == 0 {
		return nil
	}
	compiled := make([]compiledCondition, 0, len(conditions))
	for _, condition := range conditions {
		compiled = append(compiled, compileQueryCondition(condition))
	}
	return compiled
}

func compileQueryCondition(condition css.RuleCondition) compiledCondition {
	switch condition.Kind {
	case css.RuleConditionMedia:
		compiled := compiledCondition{kind: css.RuleConditionMedia}
		for alternative := range css.Values(condition.Prelude, css.Commas) {
			if alternative == "" {
				continue
			}
			compiled.media = append(compiled.media, compileQueryAlternative(alternative))
		}
		return compiled
	case css.RuleConditionContainer:
		name, body := splitContainerQueryPrelude(condition.Prelude)
		compiled := compiledCondition{kind: css.RuleConditionContainer, containerName: name}
		compiled.containerClauses = compileQueryClauses(body)
		return compiled
	default:
		return compiledCondition{kind: condition.Kind, never: true}
	}
}

func compileQueryAlternative(alternative string) compiledQueryAlternative {
	lowered := strings.TrimSpace(strings.ToLower(alternative))
	compiled := compiledQueryAlternative{}
	if lowered == "" || lowered == "all" || lowered == "screen" {
		compiled.matchesAll = true
		return compiled
	}
	body := lowered
	if strings.HasPrefix(lowered, "not ") {
		compiled.negated = true
		body = strings.TrimSpace(strings.TrimPrefix(lowered, "not"))
	}
	compiled.clauses = compileQueryClauses(body)
	return compiled
}

func compileQueryClauses(query string) []compiledQueryClause {
	features := extractQueryFeatureClauses(query)
	compiled := make([]compiledQueryClause, 0, len(features))
	for _, feature := range features {
		if clause, ok := compileQueryClause(feature); ok {
			compiled = append(compiled, clause)
		} else {
			compiled = append(compiled, compiledQueryClause{kind: queryFeatureUnknown})
		}
	}
	return compiled
}

func compileQueryClause(feature string) (compiledQueryClause, bool) {
	name, rawValue := splitQueryFeature(feature)
	clause := compiledQueryClause{requirement: containerRequirementForFeature(name)}
	switch name {
	case "width", "inline-size":
		clause.kind = queryFeatureWidth
	case "min-width", "min-inline-size":
		clause.kind, clause.op = queryFeatureWidth, queryCompareMin
	case "max-width", "max-inline-size":
		clause.kind, clause.op = queryFeatureWidth, queryCompareMax
	case "height", "block-size":
		clause.kind = queryFeatureHeight
	case "min-height", "min-block-size":
		clause.kind, clause.op = queryFeatureHeight, queryCompareMin
	case "max-height", "max-block-size":
		clause.kind, clause.op = queryFeatureHeight, queryCompareMax
	case "aspect-ratio":
		clause.kind = queryFeatureAspectRatio
	case "min-aspect-ratio":
		clause.kind, clause.op = queryFeatureAspectRatio, queryCompareMin
	case "max-aspect-ratio":
		clause.kind, clause.op = queryFeatureAspectRatio, queryCompareMax
	case "orientation":
		switch strings.ToLower(strings.TrimSpace(rawValue)) {
		case "portrait":
			return compiledQueryClause{kind: queryFeatureOrientation, portrait: true, requirement: clause.requirement}, true
		case "landscape":
			return compiledQueryClause{kind: queryFeatureOrientation, portrait: false, requirement: clause.requirement}, true
		default:
			return compiledQueryClause{}, false
		}
	default:
		return compiledQueryClause{}, false
	}
	value, ok := parseQueryValue(rawValue)
	if !ok {
		return compiledQueryClause{}, false
	}
	clause.value = value
	return clause, true
}

func compiledConditionsMatch(conditions []compiledCondition, node *uinode.Node, queries *QueryEnvironment) bool {
	for i := range conditions {
		if !conditions[i].matches(node, queries) {
			return false
		}
	}
	return true
}

func (c *compiledCondition) matches(node *uinode.Node, queries *QueryEnvironment) bool {
	if c.never {
		return false
	}
	switch c.kind {
	case css.RuleConditionMedia:
		if queries == nil {
			return false
		}
		return c.matchesMedia(queries.Viewport)
	case css.RuleConditionContainer:
		if queries == nil || node == nil {
			return false
		}
		return c.matchesContainer(node, queries)
	default:
		return false
	}
}

func (c *compiledCondition) matchesMedia(viewport Viewport) bool {
	for i := range c.media {
		if c.media[i].matches(viewport) {
			return true
		}
	}
	return false
}

func (a *compiledQueryAlternative) matches(viewport Viewport) bool {
	result := a.matchesAll
	if !result {
		all := true
		for i := range a.clauses {
			if !a.clauses[i].matches(viewport.Width, viewport.Height) {
				all = false
				break
			}
		}
		result = all
	}
	if a.negated {
		return !result
	}
	return result
}

func (c *compiledCondition) matchesContainer(node *uinode.Node, queries *QueryEnvironment) bool {
	for ancestor := node.Parent; ancestor != nil; ancestor = ancestor.Parent {
		ancestorStyle, ok := queries.Styles.Get(ancestor)
		if !ok || !containerTypeSupportsQuery(ancestorStyle.ContainerType.Keyword, containerRequirementInline) {
			continue
		}
		if c.containerName != "" && !containerNameMatches(ancestorStyle.ContainerName, c.containerName) {
			continue
		}
		metrics, ok := queries.ContainerMetrics[ancestor]
		if !ok {
			continue
		}
		for i := range c.containerClauses {
			clause := &c.containerClauses[i]
			if !containerTypeSupportsQuery(ancestorStyle.ContainerType.Keyword, clause.requirement) {
				return false
			}
			if !clause.matches(metrics.Width, metrics.Height) {
				return false
			}
		}
		return true
	}
	return false
}
