package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// callerPartSearch is one holdsCallerPart walk. whole is whether it went into every type it met.
type callerPartSearch struct {
	lowering *lowering
	seen     map[*checker.Type]bool
	nesting  typeNesting
	// conditionals is how many conditional types are open on the search's path.
	conditionals int
	whole        bool
}

// holds opens a type part by part. What it opens is listed, and any other type still waiting on a type parameter counts
// as holding a caller's part (unopenedPart), so a kind of type nobody listed stops a value instead of letting it by.
func (search *callerPartSearch) holds(part *checker.Type) bool {
	if part == nil || search.seen[part] {
		return false
	}
	if known, asked := search.lowering.callerPartHolders[part]; asked {
		return known
	}
	search.seen[part] = true
	switch {
	case part.Flags()&checker.TypeFlagsUnionOrIntersection != 0:
		return search.any(part.Types())
	case part.Flags()&checker.TypeFlagsIndexedAccess != 0:
		return search.lowering.isCallerPart(part)
	case part.Flags()&checker.TypeFlagsIndex != 0:
		return true
	case part.Flags()&checker.TypeFlagsTypeParameter != 0:
		// tsc takes only a type parameter's own values into it.
		return false
	case part.Flags()&checker.TypeFlagsSubstitution != 0:
		return search.holds(part.AsSubstitutionType().BaseType())
	case search.lowering.unopenedPart(part):
		return part.Flags()&checker.TypeFlagsObject == 0 ||
			search.lowering.overKeys(part) ||
			search.holds(mappedTemplate(search.lowering.checker, part))
	case part.Flags()&checker.TypeFlagsConditional != 0:
		if search.conditionals == typeNestingLimit {
			return true
		}
		search.conditionals++
		defer func() { search.conditionals-- }()
		return search.any(conditionalBranches(search.lowering.checker, part))
	case part.Flags()&checker.TypeFlagsObject == 0:
		return false
	}
	entered, leave := search.nesting.enter(part)
	defer leave()
	if !entered {
		// A generic that instantiates itself deeper holds, below here, what its levels above do.
		search.whole = false
		return false
	}
	if libraryReference(part) {
		return search.any(search.lowering.checker.GetTypeArguments(part))
	}
	return search.members(part)
}

func (search *callerPartSearch) any(parts []*checker.Type) bool {
	for _, part := range parts {
		if search.holds(part) {
			return true
		}
	}
	return false
}

// members searches an object type's signatures, index signatures and properties.
func (search *callerPartSearch) members(part *checker.Type) bool {
	typeChecker := search.lowering.checker
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		for _, signature := range typeChecker.GetSignaturesOfType(part, kind) {
			if libraryGeneric(signature) {
				continue
			}
			if search.holds(typeChecker.GetReturnTypeOfSignature(signature)) {
				return true
			}
			for _, parameter := range signature.Parameters() {
				if search.holds(typeChecker.GetTypeOfSymbol(parameter)) {
					return true
				}
			}
		}
	}
	for _, index := range typeChecker.GetIndexInfosOfType(part) {
		if search.holds(index.ValueType()) {
			return true
		}
	}
	for _, property := range typeChecker.GetPropertiesOfType(part) {
		if search.holds(typeChecker.GetTypeOfSymbol(property)) {
			return true
		}
	}
	return false
}
