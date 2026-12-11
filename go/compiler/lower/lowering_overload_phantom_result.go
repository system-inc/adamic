package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// overloadPhantomResult judges an overload whose promised result differs from the implementation's only by
// phantom brands (Adamic.md#casts.overload-brand-result, with :32's presence refusals), as Adamic ruled on #z1qkw7d. It
// answers whether the overload is served here, and the refusal that stops it when it's a mint .a doesn't admit.
//
// A promised result that's a phantom extension at the top (phantomExtension: an interface extending one
// base and adding only phantom members) is an overload mint: the claim a brand mint's cast makes, made at
// the declaration for every call that resolves to the overload. tsc's getPathComponents promises
// PathPathComponents, an Array<Path> extension with a phantom brand member, over an implementation that
// returns string[] (#z5d0jye step 3). It's held to the cast's rule exactly, brandMintOf, judged as a type
// with no value behind it (a nil operand), since the census reads signatures, not returns. Only a primitive
// brand on the elements comes off first (overloadMintSource), which is that rule's own silent erasure. The
// mint is accepted in .ts and listed in the checked report as the overload's (recordOverloadMint), and
// refused in .a, as a cast's mint is, at each call the overload's verdict stops. An extension brandMintOf
// refuses isn't served here, whatever its base: a member that isn't phantom, a chain of extensions over the
// chain's last base, or a value that doesn't relate to the base.
//
// A primitive phantom brand, at the top or on an array's elements, stays the silent erasure it is for a
// cast (Adamic.md#casts.phantom-string-brands, overloadPrimitiveBrands).
//
// Any array brand that differs, on the array or on its elements, needs the returned array fresh
// (overloadReturnsFreshArray): otherwise one array is held both as string[] and as Path[], and a plain
// string pushed through the first reads back through the second as a Path no mint made, or an alias's
// push breaks the sortedness a Sorted brand claims; that's the pairing invariance refuses everywhere else
// (Compiler's condition, read by Adamic as any array brand). A readonly promise doesn't lift it, since
// the alias that writes is another one.
func (lowering *lowering) overloadPhantomResult(
	implementation, overload *ast.Node,
	label string,
	produced, promised *checker.Type,
) (bool, error) {
	from, to := lowering.concrete(produced), lowering.concrete(promised)
	base, _ := lowering.phantomExtension(to)
	if base == nil {
		return lowering.overloadPrimitiveBrands(implementation, from, to), nil
	}
	// A narrow overload's every call checks its result through the brand's view (overloadResultCheck), which
	// holds more than a mint claims, so that road keeps it.
	if lowering.narrowOverload(overload) {
		return false, nil
	}
	mint := lowering.brandMintOf(nil, lowering.overloadMintSource(from, base), to)
	if mint == nil {
		return false, nil
	}
	if lowering.isArrayType(base) && !lowering.overloadReturnsFreshArray(implementation, map[*ast.Node]bool{}) {
		return false, nil
	}
	if strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(overload)), ".a") {
		return false, &Refused{
			Where: lowering.program.Where(overload),
			What: label +
				" result " +
				lowering.checker.TypeToString(promised) +
				", a brand mint in .a: an overload result that adds only its phantom member " +
				strings.Join(mint.members, ", ") +
				" to implementation result " +
				lowering.checker.TypeToString(produced),
			Fix: "mint the brand in a .ts file, where the overload is accepted and listed in the checked report " +
				"(Adamic.md#casts.brand-mint)",
		}
	}
	lowering.recordOverloadMint(overload, label, promised, mint)
	return true, nil
}

// overloadMintSource is produced as brandMintOf judges it against base, the promised extension's base: base
// itself when both are arrays of one mutability whose elements differ only by a primitive phantom brand
// (phantomBrandOnly), so only the extension's own members are left to the mint. That's getPathComponents'
// string[] against Array<Path>. Otherwise it's produced. base is asked of the checker directly, so the base
// of a chain of extensions is never an array here, and the chain is judged whole.
func (lowering *lowering) overloadMintSource(produced, base *checker.Type) *checker.Type {
	if !lowering.isArrayType(produced) ||
		!lowering.checker.IsArrayType(base) ||
		lowering.isLibraryType(produced, "ReadonlyArray") != lowering.isLibraryType(base, "ReadonlyArray") {
		return produced
	}
	if lowering.phantomBrandOnly(
		lowering.concrete(lowering.elementTypeOfArray(produced)),
		lowering.concrete(lowering.checker.GetElementTypeOfArrayType(base)),
	) {
		return base
	}
	return produced
}

// phantomBrandOnly is whether from and to differ only by a primitive phantom brand, read both ways, the test
// censusOverload makes of a whole result before any other (Adamic.md#casts.phantom-string-brands).
func (lowering *lowering) phantomBrandOnly(from, to *checker.Type) bool {
	return (lowering.hasPhantom(from) || lowering.hasPhantom(to)) &&
		lowering.phantomCast(from, to) &&
		lowering.phantomAssignable(from, to) &&
		lowering.phantomAssignable(to, from)
}

// overloadPrimitiveBrands says whether produced and promised, neither a phantom extension the census mints,
// differ only by primitive phantom brands, at the top or as the elements of arrays of the same mutability
// (Adamic.md#casts.overload-brand-result with :32). A primitive brand comes off through phantomBase. The intersection
// spelling `Path[] & { brand }` is never stripped, since :32's refusals don't see it (Language's must). What's left
// on both sides must be the same type, and nothing else may differ.
func (lowering *lowering) overloadPrimitiveBrands(implementation *ast.Node, produced, promised *checker.Type) bool {
	from, to := lowering.phantomStripped(produced), lowering.phantomStripped(promised)
	if from == nil || to == nil {
		return false
	}
	if from.Id() == to.Id() {
		if lowering.isArrayType(from) {
			// Only an array brand on the implementation's result differs, which the promise drops.
			return lowering.overloadReturnsFreshArray(implementation, map[*ast.Node]bool{})
		}
		// Only a primitive brand on the value itself differs, if anything does.
		return true
	}
	if !lowering.isArrayType(from) ||
		!lowering.isArrayType(to) ||
		lowering.isLibraryType(from, "ReadonlyArray") != lowering.isLibraryType(to, "ReadonlyArray") {
		return false
	}
	fromElement, toElement := lowering.elementTypeOfArray(from), lowering.elementTypeOfArray(to)
	if fromElement.Id() == toElement.Id() {
		// Two array types with one element and one mutability are one type, held as their base: only an
		// array brand on the implementation's result differs.
		return lowering.overloadReturnsFreshArray(implementation, map[*ast.Node]bool{})
	}
	strippedFrom, strippedTo := lowering.phantomStripped(fromElement), lowering.phantomStripped(toElement)
	if strippedFrom == nil ||
		strippedTo == nil ||
		strippedFrom.Id() != strippedTo.Id() ||
		strippedFrom.Flags()&brandablePrimitiveFlags == 0 {
		return false
	}
	return lowering.overloadReturnsFreshArray(implementation, map[*ast.Node]bool{})
}

// phantomStripped is `subjectType` with a primitive brand taken off, or `subjectType`. nil when `subjectType` can't be
// read. A phantom extension stays: one at the top of a promise is a mint, judged by overloadPhantomResult, and one
// anywhere else is a difference no erasure covers.
func (lowering *lowering) phantomStripped(subjectType *checker.Type) *checker.Type {
	if subjectType == nil {
		return nil
	}
	concrete := lowering.concrete(subjectType)
	if primitive := lowering.phantomBase(concrete); primitive != nil {
		return primitive
	}
	return concrete
}

// overloadReturnsFreshArray says whether every array function returns is one nothing else holds: an
// array literal, a freshValue copy, or the result of a direct call by name to a function declaration
// nothing can replace (directPredicateCallee, as neverCall trusts one) whose own returns all pass. A
// cycle, a nested function's return, or any other return fails closed.
//
// Mutates: visiting is the chain of functions being followed, each marked on the way in and cleared on the way
// out, so a cycle fails closed.
func (lowering *lowering) overloadReturnsFreshArray(function *ast.Node, visiting map[*ast.Node]bool) bool {
	if function == nil || function.Body() == nil || visiting[function] {
		return false
	}
	visiting[function] = true
	defer delete(visiting, function)
	if function.Body().Kind != ast.KindBlock {
		return lowering.overloadFreshArrayValue(function.Body(), visiting)
	}
	fresh, returned := true, false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if !fresh {
			return true
		}
		if ast.IsFunctionLike(node) || ast.IsClassLike(node) {
			return false // its returns are its own
		}
		if node.Kind == ast.KindReturnStatement {
			returned = true
			expression := node.AsReturnStatement().Expression
			if expression == nil || !lowering.overloadFreshArrayValue(expression, visiting) {
				fresh = false
				return true
			}
		}
		return node.ForEachChild(visit)
	}
	function.Body().ForEachChild(visit)
	return fresh && returned
}

func (lowering *lowering) overloadFreshArrayValue(written *ast.Node, visiting map[*ast.Node]bool) bool {
	expression := ast.SkipParentheses(written)
	switch expression.Kind {
	case ast.KindArrayLiteralExpression:
		return true
	case ast.KindCallExpression:
		if lowering.freshValue(expression) {
			return true
		}
		callee := ast.SkipParentheses(expression.AsCallExpression().Expression)
		symbol := lowering.symbol(callee)
		if symbol == nil || len(symbol.Declarations()) != 1 {
			return false
		}
		declaration := symbol.Declarations()[0]
		if !lowering.directPredicateCallee(callee, declaration) || declaration.Body() == nil {
			return false
		}
		return lowering.overloadReturnsFreshArray(declaration, visiting)
	case ast.KindNewExpression:
		return lowering.freshValue(expression)
	}
	return false
}
