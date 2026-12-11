package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Road B of #y533kt6 (Adamic's ruling, with Language's two musts and her generic-reader must): a call the
// guarded-array certificate serves whose claim TOut has a membership-only contract is served by its reads.
// Its NodeArray<Node> is handed back as the call's NodeArray<TOut>, with no program-wide condition on the
// views the program holds, and every element read that uses an element as TOut, or as anything narrower than
// Node, is checked against that type's contract where it's handed out, never by calling test: its kind or
// typeof when the contract is membership-only, or the whole contract, getters refused, when it isn't (Adamic's
// ruling on core.ts:326, overloadGuardedElementCheck). A read typed
// Node or wider trusts only Nodeness, which the implementation's own NodeArray<Node> holds; narrowing from
// Node to TOut goes through family 1's checked kind view, :258's proof in .a, or a checked predicate
// (#jqf1drp), each checked on its own road.
//
// The demand is static, by the read's element type, never V3's reach (#6wfvfhm): V3 demands a read by the
// allocations a view origin reaches, which for this result are the ones visitArrayWorker builds with slice
// and push, so a view of it would stop its own producer (step 0, J-xp3e4x6). Here a read is keyed by its
// element type alone (overloadGuardedKeyed), as a NodeArray tuple position's read is checked wherever it's
// lowered (ir.ViewElement's Position). A copy keeps a keyed element type, so slice, spread, concat and
// filter's result are checked at their own reads; includes, indexOf and join hand nothing to program code.
// The roads that hand an element to program code with no read of their own, sort's and toSorted's
// comparator, flatMap's callback and a Set built from the array, stop (overloadGuardedEscape).

// overloadGuardedReadClaim is one claim the read key holds: its TOut, or nil when the call's TOut holds a
// type parameter, and the element its test takes, Node for tsc's visitNodes, which every element is.
type overloadGuardedReadClaim struct {
	target, base *checker.Type
}

// overloadGuardedReadKey is which element reads road B checks, collected once per lowering, before any read
// lowers, from every call in the program whose resolved overload has the certificate's shape and whose claim
// it can name. It's wider than the calls a lowering serves, never narrower, so a read is never left out
// because the call it reads from lowered after it.
type overloadGuardedReadKey struct {
	claims  []overloadGuardedReadClaim
	related map[*checker.Type]bool
}

// overloadGuardedReadWords opens every stop a keyed read says.
const overloadGuardedReadWords = "an element read, in a program with a NodeArray result certified by its reads, "

// overloadGuardedFullRead is a keyed read checked by its element's whole contract, which
// refuseOverloadGuardedGetters judges once every accessor in the program is known.
type overloadGuardedFullRead struct {
	node     *ast.Node
	contract ir.ViewContractId
	element  string
}

// overloadGuardedFieldless names the first object contract with no field that id's graph holds as the root or
// as a union's member, or "": V3's match takes such a contract as any object, so a union holding one would pass
// whatever it's handed, a member tsc reduced to never that overloadGuardedInhabited couldn't drop, or a {} or
// empty interface arm. A field typed object or {} on its own admits any object as its type does, so it isn't
// named; a class's or a fixed tuple's contract is checked otherwise and isn't either.
//
// Mutates: seen is the walk's set of contracts already asked, shared with every call it makes so a recursive
// contract is asked once.
func overloadGuardedFieldless(program *ir.Program, id ir.ViewContractId, seen map[ir.ViewContractId]bool) string {
	fieldless := func(id ir.ViewContractId) bool {
		if id <= 0 || int(id) > len(program.ViewContracts) {
			return false
		}
		contract := program.ViewContracts[id-1]
		return contract.Kind == ir.ViewObject &&
			len(contract.Fields) == 0 &&
			contract.NominalClass == 0 &&
			!contract.FixedTuple
	}
	if len(seen) == 0 && fieldless(id) {
		return program.ViewContracts[id-1].Name
	}
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return ""
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	for _, member := range contract.Members {
		if fieldless(member) {
			return program.ViewContracts[member-1].Name
		}
		if name := overloadGuardedFieldless(program, member, seen); name != "" {
			return name
		}
	}
	for _, field := range contract.Fields {
		if name := overloadGuardedFieldless(program, field.Contract, seen); name != "" {
			return name
		}
	}
	return ""
}

// overloadGuardedContractReads is the first field contract id's graph reads whose name owned holds, or "".
//
// Mutates: seen is the walk's set of contracts already asked, shared with every call it makes so a recursive
// contract is asked once.
func overloadGuardedContractReads(
	program *ir.Program,
	id ir.ViewContractId,
	owned map[string]bool,
	seen map[ir.ViewContractId]bool,
) string {
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return ""
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	for _, field := range contract.Fields {
		if owned[field.Name] {
			return field.Name
		}
		if name := overloadGuardedContractReads(program, field.Contract, owned, seen); name != "" {
			return name
		}
	}
	for _, member := range contract.Members {
		if name := overloadGuardedContractReads(program, member, owned, seen); name != "" {
			return name
		}
	}
	return ""
}

// overloadGuardedMembershipOnly is whether contract id's runtime match (view_unions_untagged.c's
// adamic_view_untagged_plain_matches) reads only a representation or a kind field: a scalar, compared by its
// representation, which is typeof; undefined; an object with a required scalar kind field, which the match
// reads alone as the open kind selector, a tag compare for a literal kind, as predicateMembership's; or a union
// of those. An object held as a union, which the match reads as any nonprimitive, a fixed tuple, an
// intersection, a class's statics or a contract of any other kind answers false.
//
// Mutates: seen is the walk's set of contracts already asked, shared with every call it makes so a recursive
// contract is asked once.
func overloadGuardedMembershipOnly(program *ir.Program, id ir.ViewContractId, seen map[ir.ViewContractId]bool) bool {
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return false
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	if contract.Unsupported != "" || contract.Intersection {
		return false
	}
	switch contract.Kind {
	case ir.ViewScalar, ir.ViewUndefined:
		return true
	case ir.ViewObject:
		if contract.Of == ir.Union || contract.FixedTuple || contract.NominalClass != 0 {
			return false
		}
		for _, field := range contract.Fields {
			if field.Name != "kind" ||
				field.Optional ||
				field.Contract <= 0 ||
				int(field.Contract) > len(program.ViewContracts) {
				continue
			}
			child := program.ViewContracts[field.Contract-1]
			return child.Kind == ir.ViewScalar &&
				(child.Of == ir.Number || child.Of == ir.Boolean || child.Of == ir.String)
		}
		return false
	case ir.ViewUnion:
		if len(contract.Members) == 0 {
			return false
		}
		for _, member := range contract.Members {
			if !overloadGuardedMembershipOnly(program, member, seen) {
				return false
			}
		}
		return true
	}
	return false
}
