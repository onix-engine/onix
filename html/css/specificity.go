package css

type SelectorAnalysis struct {
	Specificity      Specificity
	InputDependent   bool
	SiblingMutation  bool
	DocumentMutation bool
}

// Analyze computes specificity and invalidation dependencies in one traversal.
// All branches can affect matching, even where only one or no branch contributes
// to the specificity of the functional pseudo-class.
func (selector Selector) Analyze() SelectorAnalysis {
	var result SelectorAnalysis
	for _, part := range selector.Parts {
		if part.Combinator == combinatorAdjacent || part.Combinator == combinatorSibling {
			result.SiblingMutation = true
		}
		if part.ID != "" {
			result.Specificity.ID++
		}
		result.Specificity.Class += len(part.Classes) + len(part.Attributes)
		if part.Tag != "" && part.Tag != "*" {
			result.Specificity.Tag++
		}
		for _, pseudo := range part.PseudoClasses {
			switch pseudo.Name {
			case "is", "not", "where":
				var highest Specificity
				for _, nested := range pseudo.Selectors {
					child := nested.Analyze()
					result.InputDependent = result.InputDependent || child.InputDependent
					result.SiblingMutation = result.SiblingMutation || child.SiblingMutation
					result.DocumentMutation = result.DocumentMutation || child.DocumentMutation
					if child.Specificity.Compare(highest) > 0 {
						highest = child.Specificity
					}
				}
				if pseudo.Name != "where" {
					result.Specificity = addSpecificity(result.Specificity, highest)
				}
				continue
			case "hover", "active", "focus", "focus-visible", "focus-within":
				result.InputDependent = true
			case "root", "first-child", "last-child", "only-child", "first-of-type", "last-of-type", "only-of-type", "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type", "empty", "disabled", "enabled", "checked", "indeterminate", "placeholder-shown":
			default:
				// Unknown pseudo-classes may depend on nodes outside this subtree.
				result.DocumentMutation = true
			}
			result.Specificity.Class++
		}
	}
	return result
}

// Compare orders selector specificity by ID, class and tag counts.
func (left Specificity) Compare(right Specificity) int {
	switch {
	case left.ID != right.ID:
		return left.ID - right.ID
	case left.Class != right.Class:
		return left.Class - right.Class
	default:
		return left.Tag - right.Tag
	}
}

func addSpecificity(left, right Specificity) Specificity {
	return Specificity{ID: left.ID + right.ID, Class: left.Class + right.Class, Tag: left.Tag + right.Tag}
}
