package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// Family 17, Adamic's ruling of Nov 22 (#1atvfp5): Object.keys, values and entries, and encodeJson,
// stop as "Object enumeration with getter or accessor descriptors" only for a get or set accessor
// whose object can reach the enumerated operand by the type graph, no longer for any accessor anywhere
// in the program. The premise: a value at a typed slot is something assignable to that slot's type, so
// an accessor whose owner isn't assignable to any type the enumeration reads can't be on the operand,
// nor on anything encodeJson reads under it. An accessor that does reach stays refused (rulings rows
// 306 and 309 stand), and every doubt reaches: an operand whose types can't all be classified keeps
// the program-wide scan of before, and so does an accessor whose owner can't be named.

// enumerationReachDepth bounds encodeJson's walk under its operand; a type past it makes reach unknown.
const enumerationReachDepth = 16

// enumerationAccessorReach is one enumeration's question to every accessor in the program: the operand,
// whether the enumeration reads under it (encodeJson does, at any depth; Object.keys, values and entries
// read the operand's own properties), and what's worked out from them on the first accessor met.
type enumerationAccessorReach struct {
	operand *ast.Node
	deep    bool
	modules []*ast.SourceFile
	// read is set once the types below are collected.
	read    bool
	unknown bool
	types   []*checker.Type
	// classes are the program's class declarations and expressions, collected on the first class
	// accessor met.
	classes []*ast.Node
}

// enumerationGenericContext reports whether a declaration, or anything it's inside, has type parameters.
func enumerationGenericContext(node *ast.Node) bool {
	for around := node; around != nil; around = around.Parent {
		if ast.IsFunctionLike(around) && around.FunctionLikeData() != nil ||
			around.Kind == ast.KindClassDeclaration ||
			around.Kind == ast.KindClassExpression ||
			around.Kind == ast.KindInterfaceDeclaration ||
			around.Kind == ast.KindTypeAliasDeclaration {
			if len(around.TypeParameters()) != 0 {
				return true
			}
		}
	}
	return false
}

// enumerationReachSite is an enumeration the guard admitted beside an accessor (enumerationDescriptors):
// where it's lowered, the question it asked every accessor with the read types it answered, and whether
// it's the checked call, which asks the guard a second time.
type enumerationReachSite struct {
	where   *ast.Node
	reach   enumerationAccessorReach
	checked bool
}
