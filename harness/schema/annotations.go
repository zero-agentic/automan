package schema

// Annotation tracking for unevaluatedProperties and unevaluatedItems:
// annotating checks record which properties and items a schema evaluated.
// Only schemas that use those keywords compile into these closures.

// annotations are what a schema evaluated: property names (or all of
// them), the evaluated item prefix, items matched by contains.
type annotations struct {
	props    map[string]bool
	allProps bool
	items    int
	allItems bool
	indexes  map[int]bool
}

// annotatingCheck is a check that records what it evaluated into a when it
// passes.
type annotatingCheck func(v any, a *annotations) bool

func newAnnotations() *annotations { return &annotations{} }

func merge(a, b *annotations) {
	for k := range b.props {
		addProp(a, k)
	}
	a.allProps = a.allProps || b.allProps
	if b.items > a.items {
		a.items = b.items
	}
	a.allItems = a.allItems || b.allItems
	for i := range b.indexes {
		addIndex(a, i)
	}
}

func addProp(a *annotations, key string) {
	if a.props == nil {
		a.props = map[string]bool{}
	}
	a.props[key] = true
}

func addIndex(a *annotations, index int) {
	if a.indexes == nil {
		a.indexes = map[int]bool{}
	}
	a.indexes[index] = true
}

var (
	annotatingTrue  annotatingCheck = func(any, *annotations) bool { return true }
	annotatingFalse annotatingCheck = func(any, *annotations) bool { return false }
)

type annotatingSlot struct{ check annotatingCheck }

// indirectAnnotating is the indirection a recursive reference goes through.
func indirectAnnotating(slot *annotatingSlot) annotatingCheck {
	return func(v any, a *annotations) bool { return slot.check(v, a) }
}

// ignoreAnnotations is a plain check in annotating position: it evaluates
// nothing that unevaluated* sees.
func ignoreAnnotations(check Check) annotatingCheck {
	return func(v any, _ *annotations) bool { return check(v) }
}

// withFreshAnnotations is an annotating check run as a plain check, with
// fresh annotations.
func withFreshAnnotations(check annotatingCheck) Check {
	return func(v any) bool { return check(v, newAnnotations()) }
}

// scopedAnnotating is check with uri pushed onto the dynamic scope while it
// runs.
func scopedAnnotating(scope *dynamicScope, uri string, check annotatingCheck) annotatingCheck {
	return func(v any, a *annotations) bool {
		scope.uris = append(scope.uris, uri)
		ok := check(v, a)
		scope.uris = scope.uris[:len(scope.uris)-1]
		return ok
	}
}

// isolateAnnotations: unevaluated* sees only the annotations of its own
// schema, never those of its siblings in the parent.
func isolateAnnotations(check annotatingCheck) annotatingCheck {
	return func(v any, a *annotations) bool {
		b := newAnnotations()
		if !check(v, b) {
			return false
		}
		merge(a, b)
		return true
	}
}

// annotateAll is the non-annotating keywords, then each annotating part in
// order.
func annotateAll(plain Check, parts []annotatingCheck) annotatingCheck {
	return func(v any, a *annotations) bool {
		if !plain(v) {
			return false
		}
		for _, p := range parts {
			if !p(v, a) {
				return false
			}
		}
		return true
	}
}

type propertyCheck struct {
	key   string
	check Check
}

// annotateObject is properties, patternProperties and additionalProperties.
func annotateObject(props []propertyCheck, patterns []patternCheck, additional Check) annotatingCheck {
	declared := make(map[string]bool, len(props))
	for _, p := range props {
		declared[p.key] = true
	}
	return func(v any, a *annotations) bool {
		o, ok := isObject(v)
		if !ok {
			return true
		}
		var seen []string
		for _, p := range props {
			x, ok := o[p.key]
			if !ok {
				continue
			}
			if !p.check(x) {
				return false
			}
			seen = append(seen, p.key)
		}
		for k, x := range o {
			matched := declared[k]
			for _, p := range patterns {
				if p.re.MatchString(k) {
					if !p.check(x) {
						return false
					}
					matched = true
					seen = append(seen, k)
				}
			}
			if !matched && additional != nil {
				if !additional(x) {
					return false
				}
				seen = append(seen, k)
			}
		}
		for _, k := range seen {
			addProp(a, k)
		}
		return true
	}
}

// annotateArray is prefixItems/items/additionalItems and contains with its
// bounds.
func annotateArray(prefix []Check, rest, contains Check, minContains, maxContains float64) annotatingCheck {
	return func(v any, a *annotations) bool {
		list, ok := isArray(v)
		if !ok {
			return true
		}
		m := min(len(list), len(prefix))
		for i := range m {
			if !prefix[i](list[i]) {
				return false
			}
		}
		if rest != nil {
			for i := len(prefix); i < len(list); i++ {
				if !rest(list[i]) {
					return false
				}
			}
			a.allItems = true
		}
		if m > a.items {
			a.items = m
		}
		if contains != nil {
			n := 0.0
			for i, x := range list {
				if contains(x) {
					n++
					addIndex(a, i)
				}
			}
			if n < minContains || n > maxContains {
				return false
			}
		}
		return true
	}
}

// annotateAny is anyOf (or oneOf when exactlyOne): every passing branch
// contributes its annotations.
func annotateAny(branches []annotatingCheck, exactlyOne bool) annotatingCheck {
	return func(v any, a *annotations) bool {
		n := 0
		for _, branch := range branches {
			b := newAnnotations()
			if branch(v, b) {
				n++
				merge(a, b)
			}
		}
		if exactlyOne {
			return n == 1
		}
		return n > 0
	}
}

// annotateIf is if, then and else: a passing if contributes its
// annotations even without then.
func annotateIf(cond, then, otherwise annotatingCheck) annotatingCheck {
	return func(v any, a *annotations) bool {
		b := newAnnotations()
		if cond(v, b) {
			merge(a, b)
			return then == nil || then(v, a)
		}
		return otherwise == nil || otherwise(v, a)
	}
}

// annotateDependent is one dependentSchemas entry.
func annotateDependent(key string, check annotatingCheck) annotatingCheck {
	return func(v any, a *annotations) bool {
		o, ok := isObject(v)
		return !ok || !hasOwn(o, key) || check(v, a)
	}
}

// unevaluatedProperties: every property no other keyword evaluated passes
// check.
func unevaluatedProperties(check Check) annotatingCheck {
	return func(v any, a *annotations) bool {
		o, ok := isObject(v)
		if !ok || a.allProps {
			return true
		}
		for k, x := range o {
			if !a.props[k] && !check(x) {
				return false
			}
		}
		a.allProps = true
		return true
	}
}

// unevaluatedItems: every item no other keyword evaluated passes check.
func unevaluatedItems(check Check) annotatingCheck {
	return func(v any, a *annotations) bool {
		list, ok := isArray(v)
		if !ok || a.allItems {
			return true
		}
		for i := a.items; i < len(list); i++ {
			if !a.indexes[i] && !check(list[i]) {
				return false
			}
		}
		a.allItems = true
		return true
	}
}
