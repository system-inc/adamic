package lower

import (
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A presence test of an optional member a program's interface or type literal declares, `if (host.m)`
// or `typeof host.m`, whether the member is written as a method (m?(): T) or as a field holding a
// function (m?: () => T), is read off the receiver's slot as it runs (#p2n17c4 shape 1): an
// ir.Property with Absent, of a Closure, under its consumer, never folded. The consumers are
// presenceConsumer's, the ones that only test the value; || keeps it, and stays refused for a method.
//
// Natively the read looks at the object's own slots alone (adamic_object_optional_field), while
// JavaScript's o["m"] walks the prototype chain and runs a getter. So the two agree exactly where every
// object the receiver may hold is a plain object literal and its prototype, Object.prototype, has no
// member of that name. A literal's method shorthand, { m() {} }, is an own data slot holding its closure
// (objectLiteral's KindMethodDeclaration arm), so it reads as an arrow field does (Compiler's ruling 1
// and Lower's read on shape 1). checkOptionalMemberPresence holds every recorded read to that once the
// program is lowered. It's NotYet where:
//
//  1. the member's name is one Object.prototype holds (objectPrototypeName), which a literal without
//     its own inherits on Node (Lower's must on shape 1);
//  2. lowering didn't leave the read as exactly one such field read: finishAccessors made it a
//     dispatcher's call because a getter of that name may own the receiver, or the read was lowered
//     twice, as a generic instance's is, or never kept, or another road lowered it, since the refusal
//     pass records every read it lets through, not only the ones object.go's property reaches. A
//     dispatcher's fallback read has no ViewWhere (#4gpbn7w), so it isn't counted as the read; were it
//     to keep one, its receiver is the dispatcher's parameter, which reaches the getter's class, and 4
//     stops it;
//  3. the receiver's reach is unknown: a closure's or an exported function's parameter, a for-of or
//     catch binding, a Map's value, a host value, anything the allocation graph doesn't follow;
//  4. some allocation it may reach isn't an object literal, or is a class instance (whose method is on
//     its prototype, and which also covers a class getter and an accessor literal, which accessorLiteral
//     registers as a class), a spread's copy, or record storage.
//
// A literal can't change its prototype to put a member there: a __proto__ key is refused in
// objectLiteral ("__proto__ in an object literal"), and Object.setPrototypeOf and Object.create in
// objectCallArguments (lowering_library_object.go). A store into a plain literal writes an own data slot, which
// reads the same on both backends, so stores aren't weighed; Object.defineProperty is refused but for a
// record entry, and record storage stops above.

// optionalPresenceRead is a presence test lowering read off its slot: the read, where it is, which is
// its ir.Property's ViewWhere, and the field's name.
type optionalPresenceRead struct {
	node  *ast.Node
	where string
	name  string
}

// recordOptionalPresenceRead notes node, a presence test optionalMemberPresenceTest accepts, for
// checkOptionalMemberPresence. The refusal pass calls it where it lets the read through
// (methodValueStop), so the record is as wide as the exemption; a read recorded twice is judged once.
func (lowering *lowering) recordOptionalPresenceRead(node *ast.Node) {
	access := node.AsPropertyAccessExpression()
	lowering.optionalPresenceReads = append(
		lowering.optionalPresenceReads,
		optionalPresenceRead{node: node, where: lowering.program.Where(node), name: lowering.fieldName(access.Name())},
	)
}

// optionalPresenceKey finds a recorded read's ir.Property again: its ViewWhere and its Name.
type optionalPresenceKey struct {
	where string
	name  string
}

// optionalMemberPresenceTest reports whether node reads an optional member only to test for it: every
// declaration of the member is a method or property signature with a question token in a file the
// program wrote, never TypeScript's library, Node's types or the prelude, and the member's type, once
// undefined is taken out, can be called. A class's optional method is a method declaration, so it and any
// merge holding one stay refused. A test of setBlocking off stdout's handle is the host's, and stays as it
// was: both backends' handle holds it as a closure of its own (#0bxc4jh), so its test reads alike, and
// stdoutHandleSetBlockingRefusal judges every read of it (#5abf5v8), where this check would stop it for a
// receiver the program didn't build (node_process_terminal.a).
func (lowering *lowering) optionalMemberPresenceTest(node *ast.Node) bool {
	if node.Kind != ast.KindPropertyAccessExpression || !presenceConsumer(node) {
		return false
	}
	if node.Name().Text() == "setBlocking" &&
		lowering.stdoutHandleOrigin(node.AsPropertyAccessExpression().Expression, 0) {
		return false
	}
	symbol := lowering.checker.GetSymbolAtLocation(node)
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind != ast.KindMethodSignature && declaration.Kind != ast.KindPropertySignature ||
			!ast.HasQuestionToken(declaration) {
			return false
		}
		file := ast.GetSourceFileOfNode(declaration)
		if load.IsLibrary(file) || load.IsNodeLibrary(file) || load.IsPrelude(file) {
			return false
		}
	}
	return len(lowering.checker.GetSignaturesOfType(
		lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(symbol)),
		checker.SignatureKindCall,
	)) > 0
}

// objectPrototypeName reports whether a plain object literal inherits a member named name. Which names
// the global Object interface declares is asked of the checker by symbol, so the bundled library says
// (constructor, toString, valueOf and the rest), and a program's own augmentation of Object counts too.
// Node's Object.prototype also holds __proto__ and the __defineGetter__ family, which the library
// doesn't declare; each begins with two underscores, so any such name counts, with no list here to keep.
// Where the checker has no Object interface to ask, every name counts.
func (lowering *lowering) objectPrototypeName(name string) bool {
	if strings.HasPrefix(name, "__") {
		return true
	}
	object := lowering.checker.GetGlobalSymbol("Object", ast.SymbolFlagsInterface, nil)
	if object == nil {
		return true
	}
	return lowering.checker.GetPropertyOfType(lowering.checker.GetDeclaredTypeOfSymbol(object), name) != nil
}

// checkOptionalMemberPresence holds each presence test lowering read off its slot to what the receiver
// may hold, as the comment above says.
func (lowering *lowering) checkOptionalMemberPresence() error {
	if len(lowering.optionalPresenceReads) == 0 {
		return nil
	}
	// A copy of the program numbers its allocation sites, as newAccessorReach's does, so the program
	// itself is left as lowering made it.
	numbered := *lowering.result
	numbered.Functions = append([]ir.Function(nil), lowering.result.Functions...)
	assignAllocationSites(&numbered)
	recorded := map[optionalPresenceKey]bool{}
	for _, read := range lowering.optionalPresenceReads {
		recorded[optionalPresenceKey{where: read.where, name: read.name}] = true
	}
	found := map[optionalPresenceKey][]ir.Property{}
	inspect := func(node any) bool {
		if read, isProperty := node.(ir.Property); isProperty && read.Absent && read.Of == ir.Closure {
			if key := (optionalPresenceKey{where: read.ViewWhere, name: read.Name}); recorded[key] {
				found[key] = append(found[key], read)
			}
		}
		return true
	}
	walk(numbered.Main, inspect)
	for _, function := range numbered.Functions {
		walk(function.Body, inspect)
	}
	graph := lowering.flowGraph(&numbered)
	var regexpGraph *allocationFlowGraph
	if lowering.regexpServedView {
		// Allocations use negative sites. Reserve one positive site for this proof
		// alone, so a RegExp is known without admitting any other host source.
		regexpGraph = lowering.flowGraph(&numbered)
		regexpGraph.entry = regexpPresenceEntry
	}
	judged := map[optionalPresenceKey]bool{}
	for _, read := range lowering.optionalPresenceReads {
		if lowering.firstLinkSkips(read.node) {
			continue
		}
		key := optionalPresenceKey{where: read.where, name: read.name}
		if judged[key] {
			continue
		}
		judged[key] = true
		tested := "a presence test of optional member " + read.name
		if lowering.objectPrototypeName(read.name) {
			return lowering.notYet(read.node, tested+
				", a name Object.prototype holds too, which Node finds on an object without its own where native reads own slots alone")
		}
		var dispatched []presenceReach
		for _, note := range lowering.dispatchedPresenceReads {
			if note.where == key.where && note.name == key.name {
				dispatched = append(dispatched, note.receiver)
			}
		}
		switch {
		case len(found[key]) == 1 && len(dispatched) == 0:
			receiverGraph := graph
			served := read.name == "test" && lowering.regexpServedView && lowering.regexpServedPresence(read.node)
			if served {
				receiverGraph = regexpGraph
			}
			allocations := receiverGraph.ReachingAllocations(found[key][0].Object)
			if served {
				// Only the proved RegExp allocations bypass the own-slot judgment.
				allocations.Sites = withoutRegExpPresenceSite(allocations.Sites)
			}
			if judgePresenceReceiverError := lowering.judgePresenceReceiver(
				read,
				tested,
				presenceReachOf(receiverGraph, allocations, nil, read.name),
			); judgePresenceReceiverError != nil {
				return judgePresenceReceiverError
			}
		case len(found[key]) == 0 && len(dispatched) > 0:
			// finishAccessors made the read a dispatcher's call (#4gpbn7w's road): it calls a getter of the
			// name on an object whose class owns one, and otherwise reads the slot as the read did. So each
			// receiver is judged by what finishAccessors read of it from the graph and owners that dispatch
			// was decided by, where a class instance passes only when the dispatcher calls its getter
			// (Compiler's and Lower's ruling on shape 1).
			for _, receiver := range dispatched {
				if judgePresenceReceiverError := lowering.judgePresenceReceiver(
					read,
					tested,
					receiver,
				); judgePresenceReceiverError != nil {
					return judgePresenceReceiverError
				}
			}
		default:
			return lowering.notYet(read.node, tested+" that lowering didn't leave as one field read")
		}
	}
	return nil
}

// dispatchedPresenceRead is a presence read finishAccessors made a dispatcher's call: the key the read
// had, and what its receiver may hold.
type dispatchedPresenceRead struct {
	where, name string
	receiver    presenceReach
}

// presenceReach is what a presence read's receiver may hold, read from an allocation graph: unknown, with
// why, or each allocation it may reach.
type presenceReach struct {
	unknown bool
	reasons []string
	sites   []presenceSite
}

// presenceSite is one allocation a receiver may reach: whether it's an object literal, its class, whether
// a spread made it or it's record storage, and whether it owns an accessor of the read's name, which
// finishAccessors' dispatcher calls the getter of.
type presenceSite struct {
	literal, spread, record, getterOwned bool
	class                                int
}

// presenceReachOf reads allocations, in graph's numbering, as a presenceReach; owners, when a dispatcher
// took the read, is the accessor owners it was decided by.
func presenceReachOf(
	graph *allocationFlowGraph,
	allocations ir.AllocationSet,
	owners map[int]map[string]bool,
	name string,
) presenceReach {
	reach := presenceReach{unknown: allocations.Unknown, reasons: allocations.Reasons}
	if allocations.Unknown {
		return reach
	}
	records := graph.projectionIndex().records
	for _, site := range allocations.Sites {
		literal, isLiteral := records[site]
		reach.sites = append(reach.sites, presenceSite{
			literal:     isLiteral,
			class:       literal.Class,
			spread:      literal.Spread != nil,
			record:      literal.Record,
			getterOwned: owners[site][name],
		})
	}
	return reach
}

// judgePresenceReceiver stops a presence read unless every allocation its receiver may reach reads the
// same on both backends: a plain object literal, or, for a read a dispatcher took, a class instance whose
// getter of the name the dispatcher calls and whose class chain holds no method of that name, which Node
// would find on the prototype first.
func (lowering *lowering) judgePresenceReceiver(read optionalPresenceRead, tested string, reach presenceReach) error {
	if reach.unknown {
		return lowering.notYet(read.node, tested+
			" whose receiver may hold a value the program didn't build as a plain object literal ("+
			strings.Join(reach.reasons, "; ")+
			")")
	}
	for _, site := range reach.sites {
		switch {
		case !site.literal:
			return lowering.notYet(
				read.node,
				tested+" whose receiver may be an allocation that isn't an object literal",
			)
		case site.class != 0 && (!site.getterOwned || lowering.classChainHasMethod(site.class, read.name)):
			return lowering.notYet(
				read.node,
				tested+" whose receiver may be a class instance, whose method lives on its prototype, not an own slot",
			)
		case site.spread:
			return lowering.notYet(read.node, tested+" whose receiver may be an object a spread made")
		case site.record:
			return lowering.notYet(read.node, tested+" whose receiver may be record storage")
		}
	}
	return nil
}

// classChainHasMethod is whether class's method table, which holds its bases' methods too, has a method
// named name, its accessors' own entries aside (DynamicKeyedMethodNames).
func (lowering *lowering) classChainHasMethod(class int, name string) bool {
	return slices.Contains(lowering.result.DynamicKeyedMethodNames(class), name)
}

// This proof distinguishes only RegExp construction; every other host remains unknown.
func regexpPresenceEntry(value ir.Expression) int {
	if _, ok := value.(ir.RegExpNew); ok {
		return 1
	}
	return 0
}

// Never edit a memoized allocation set when removing the proof's RegExp marker.
func withoutRegExpPresenceSite(sites []int) []int {
	return slices.DeleteFunc(slices.Clone(sites), func(site int) bool { return site == 1 })
}
