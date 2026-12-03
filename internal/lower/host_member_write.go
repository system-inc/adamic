package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// hostMemberWrite is a write recv.m = value whose m a program declares as a method of an interface or a
// type literal, which lowering let through where main stops it (hostMemberWritable) and checkHostMemberWrites
// judges once lowering is done: target is the write, value what it writes, site its store's
// ir.SetProperty.Site, the mark that finds the store again after assignAllocationSites renumbers every
// body, or 0 while lowering hasn't stored it, and stop the error main gives for the write, unchanged:
// methodValueRefusal's refusal of a method read as a value where that rule refuses it, or setProperty's
// stop at replacing a represented method where it doesn't. The deferral may only admit, so every road
// that doesn't end in a store checkHostMemberWrites admits ends in stop, but for a value that doesn't fit
// a type the literal is held as, whose stop is checkHostMemberWrites' own (hostMemberHolder).
type hostMemberWrite struct {
	target *ast.Node
	value  *ast.Node
	site   int
	stop   error
}

// hostMemberWritable says whether target, a property access, is the whole left side of a plain `=`
// statement and names a method member every declaration of which is a method signature of an interface
// or a type literal the program wrote, never TypeScript's library, Node's types or the prelude, and
// never optional. tsc patches its host interfaces' members so (program.ts:547, `host.readFile =
// fileName => {...}`), shape 2 of #p2n17c4. Such a write is a field store on a program object literal,
// whose method-syntax member and arrow property are both a field holding a closure, so the unbound-method
// rule (methodValueRefusal) and lowering's method-replacement stop (setProperty) defer their stop to
// checkHostMemberWrites (deferHostMemberWrite), which holds the write to what's known about it once the
// program is lowered and gives that stop back where it can't admit it (#fj0vqtf, wave 1).
// A class's own method, a library's or a host's, a logical or compound assignment, and a write used as a
// value are untouched by this and stay refused where they were.
func (lowering *lowering) hostMemberWritable(target *ast.Node) bool {
	return hostMemberAssignment(target) != nil && lowering.hostMemberDeclared(target)
}

// hostMemberDeclared says whether node, a property access by a name, never ?., names a method member every
// declaration of which is a method signature of an interface or a type literal the program wrote, never
// TypeScript's library, Node's types or the prelude, and never optional: the member a write
// (hostMemberWritable) or a read as a value (hostMemberReadable) defers its stop for.
func (lowering *lowering) hostMemberDeclared(node *ast.Node) bool {
	if node.Kind != ast.KindPropertyAccessExpression ||
		node.AsPropertyAccessExpression().QuestionDotToken != nil ||
		!ast.IsIdentifier(node.Name()) {
		return false
	}
	member := lowering.checker.GetSymbolAtLocation(node)
	if member == nil || member.Flags&ast.SymbolFlagsMethod == 0 || member.Flags&ast.SymbolFlagsOptional != 0 {
		return false
	}
	roots := lowering.checker.GetRootSymbols(member)
	if len(roots) == 0 {
		return false
	}
	for _, root := range roots {
		if len(root.Declarations) == 0 {
			return false
		}
		for _, declaration := range root.Declarations {
			if declaration.Kind != ast.KindMethodSignature ||
				declaration.Parent == nil ||
				declaration.Parent.Kind != ast.KindInterfaceDeclaration &&
					declaration.Parent.Kind != ast.KindTypeLiteral {
				return false
			}
			file := ast.GetSourceFileOfNode(declaration)
			if load.IsLibrary(file) || load.IsNodeLibrary(file) || load.IsPrelude(file) {
				return false
			}
		}
	}
	return true
}

// hostMemberAssignment is the plain `=` statement whose whole left side target is, through any
// parentheses, when target is a property access by a name, never ?., and nil otherwise.
func hostMemberAssignment(target *ast.Node) *ast.Node {
	if target.Kind != ast.KindPropertyAccessExpression ||
		target.AsPropertyAccessExpression().QuestionDotToken != nil ||
		!ast.IsIdentifier(target.Name()) {
		return nil
	}
	held := target
	for held.Parent != nil && held.Parent.Kind == ast.KindParenthesizedExpression {
		held = held.Parent
	}
	assignment := held.Parent
	if assignment == nil ||
		assignment.Kind != ast.KindBinaryExpression ||
		assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken ||
		assignment.AsBinaryExpression().Left != held {
		return nil
	}
	if assignment.Parent == nil || assignment.Parent.Kind != ast.KindExpressionStatement {
		return nil
	}
	return assignment
}

// deferHostMemberWrite holds a write hostMemberWritable lets through to checkHostMemberWrites, with stop,
// the error main gives for it there. The first stop recorded for a write is main's, since main stops at
// it: methodValueRefusal's, in refuse's walk, comes before setProperty's, which then records nothing.
func (lowering *lowering) deferHostMemberWrite(target *ast.Node, stop error) {
	for _, write := range lowering.hostMemberWrites {
		if write.target == target {
			return
		}
	}
	lowering.hostMemberWrites = append(
		lowering.hostMemberWrites,
		hostMemberWrite{target: target, value: hostMemberAssignment(target).AsBinaryExpression().Right, stop: stop},
	)
	if lowering.hostMemberFirst == nil {
		lowering.hostMemberFirst = stop
	}
}

// hostMemberStored marks the write at target as lowered to the store at site. A write lowered again, as a
// retried lowering does, is marked with its latest store, the one the program holds.
func (lowering *lowering) hostMemberStored(target *ast.Node, site int) {
	for index := range lowering.hostMemberWrites {
		if lowering.hostMemberWrites[index].target == target {
			lowering.hostMemberWrites[index].site = site
		}
	}
}

// hostMemberPending is the error a lowering that stops before checkHostMemberWrites has judged its writes
// and its values returns: the first deferred stop, a write's or a value read's (hostMemberFirst), where
// one was deferred, since main stops there, before whatever stopped this lowering later (a refusal later
// in refuse's walk, a stop in a later pass), and err otherwise. Once checkHostMemberWrites has judged
// them, a later stop is the program's own.
func (lowering *lowering) hostMemberPending(regexpServedPendingError error) error {
	if regexpServedPendingError == nil || lowering.hostMemberJudged || lowering.hostMemberFirst == nil {
		return regexpServedPendingError
	}
	return lowering.hostMemberFirst
}

// checkHostMemberWrites judges each write hostMemberWritable let through, on the shared allocation graph
// once lowering is done, since what reaches a receiver is known only then (Lower's design on #fj0vqtf,
// with Language's must and conditions, Adamic's ruling):
//
//  1. Reach: every allocation reaching the receiver is a program object literal, never a class's
//     instance, whose method is no own field, nor a record, nor something the graph can't follow
//     (ReachingAllocations' Unknown: a parameter of a closure, an opaque call, a host value), which fails
//     closed. A literal with an accessor is a class to lowering (accessorLiteral), so a member it
//     implements with a get or set pair, which Node runs on the write, stops here too (shape 1's ground).
//  2. Shape: each such literal holds m as a field of its own, and isn't made with a spread.
//  3. Holders: the value fits m in every type each literal is held as (entriesRecordHandles, #ny0c3gb's
//     handles: an annotated variable, a parameter, a property, an element, an argument, a return, an
//     `as` target), judged as #9dmh4em judges a method seen as a writable field. tsc's view rule relates a
//     method covariantly, so a literal held as `Narrow { read(): string }` can be seen as
//     `Wide { read(): string | undefined }`, and a write through Wide would put undefined where every
//     call through Narrow reads a string (Language's h1). A literal held nowhere more specific than
//     itself is held as its own type, as entriesRecordHandles holds it, and one whose holders can't be
//     named fails closed.
//
// A write to an object that may be frozen is an ir.SetProperty like any other, so it throws Node's
// TypeError where Object.freeze reached it (ir.Program's FrozenWriteMayThrow). A write any rule can't
// admit stops as main stops it (hostMemberWrite's stop), but for rule 3's value that doesn't fit, a new
// NotYet at the write in its own words, since that's the one stop main never reaches.
func (lowering *lowering) checkHostMemberWrites() error {
	lowering.hostMemberJudged = true
	if len(lowering.hostMemberWrites) == 0 && len(lowering.hostMemberValues) == 0 {
		return nil
	}
	assignAllocationSites(lowering.result)
	stores := map[int]ir.SetProperty{}
	inspect := func(node any) bool {
		if store, isStore := node.(ir.SetProperty); isStore && store.Site > 0 {
			stores[store.Site] = store
		}
		return true
	}
	walk(lowering.result.Main, inspect)
	for _, function := range lowering.result.Functions {
		walk(function.Body, inspect)
	}
	graph := lowering.flowGraph(lowering.result)
	for _, write := range lowering.hostMemberWrites {
		if lowering.firstLinkSkips(write.target) {
			continue
		}
		// A write lowering never stored, as setProperty wrote it (another road lowered it, or a retried
		// lowering left it out), or a store a later pass reshaped, can't be judged, so it fails closed.
		store, lowered := stores[write.site]
		if write.site == 0 || !lowered {
			return write.stop
		}
		reaches := graph.ReachingAllocations(store.Object)
		if hostMemberReachError := lowering.hostMemberReach(
			write.stop,
			reaches,
			graph.projectionIndex(),
		); hostMemberReachError != nil {
			return hostMemberReachError
		}
		if hostMemberLiteralsError := lowering.hostMemberLiterals(
			write,
			store,
			reaches,
			graph.projectionIndex(),
		); hostMemberLiteralsError != nil {
			return hostMemberLiteralsError
		}
	}
	// The values read off the same literals are judged on the same graph, once every write is
	// (host_member_value.go, wave 2).
	return lowering.checkHostMemberValues(graph, stores)
}

// hostMemberWriting is how hostMemberHolder's stop begins: the member and the receiver it's written
// through, as the source spells it.
func (lowering *lowering) hostMemberWriting(write hostMemberWrite, store ir.SetProperty) string {
	return "a write to method " +
		store.Name +
		" of " +
		sourceExpression(write.target.AsPropertyAccessExpression().Expression)
}

// hostMemberReach is checkHostMemberWrites' first rule, and checkHostMemberValues' too: every allocation
// reaching the receiver is a plain program object literal, and an unknown reach fails closed. Each road it
// stops ends in stop, main's stop at the write or the value read.
func (lowering *lowering) hostMemberReach(stop error, reaches ir.AllocationSet, index *allocationProjection) error {
	if reaches.Unknown {
		// An object not known to be one of the program's literals: a closure's parameter, an opaque
		// call's result, a host value.
		return stop
	}
	for _, site := range reaches.Sites {
		literal, isLiteral := index.records[site]
		switch {
		case !isLiteral:
			// Something other than an object literal.
			return stop
		case literal.Class > 0 &&
			literal.Class <= len(lowering.result.Classes) &&
			lowering.result.Classes[literal.Class-1].Literal:
			// An object literal with an accessor, whose setter a write may run.
			return stop
		case literal.Class != 0:
			// An instance of a class, whose methods aren't fields of its own.
			return stop
		case literal.Record:
			return stop
		}
	}
	return nil
}

// hostMemberLiterals is checkHostMemberWrites' second and third rules, over each plain object literal
// reaching the receiver (hostMemberReach stopped every other site): the literal holds the member as a field
// of its own, and the value fits the member in every type the literal is held as.
func (lowering *lowering) hostMemberLiterals(
	write hostMemberWrite,
	store ir.SetProperty,
	reaches ir.AllocationSet,
	index *allocationProjection,
) error {
	value := lowering.checker.GetTypeAtLocation(write.value)
	for _, site := range reaches.Sites {
		literal, isLiteral := index.records[site]
		if !isLiteral || literal.Class != 0 || literal.Record {
			continue
		}
		if literal.Spread != nil {
			// Its member may be the spread source's, copied.
			return write.stop
		}
		held := hostMemberField(literal, store.Name)
		if held == nil {
			// The literal doesn't hold the member as a field of its own.
			return write.stop
		}
		node := lowering.hostMemberLiteralNode(held)
		if node == nil {
			// The member isn't a function written in the literal, so the types it's held as can't be named.
			return write.stop
		}
		holders := lowering.entriesRecordHandles(node)
		if len(holders) == 0 {
			return write.stop
		}
		for _, holder := range holders {
			if hostMemberHolderError := lowering.hostMemberHolder(
				write,
				store,
				value,
				holder,
			); hostMemberHolderError != nil {
				return hostMemberHolderError
			}
		}
	}
	return nil
}

// hostMemberField is the value literal holds as its own field name, set and present, or nil where it holds
// none.
func hostMemberField(literal ir.ObjectLiteral, name string) ir.Expression {
	var held ir.Expression
	for _, field := range literal.Fields {
		if field.Name == name && !field.Absent && !field.Uninitialized {
			held = field.Value
		}
	}
	return held
}

// hostMemberLiteralNode is the object literal a literal's field value was written in, found through the
// closure it holds: a method-syntax member's function, or an arrow's or a function expression's written as
// a property's whole initializer. Any other value names no literal, and is nil.
func (lowering *lowering) hostMemberLiteralNode(held ir.Expression) *ast.Node {
	made, isMade := held.(ir.MakeClosure)
	if !isMade {
		return nil
	}
	declaration := lowering.functionNodes[made.Function]
	if declaration == nil {
		return nil
	}
	var literal *ast.Node
	switch declaration.Kind {
	case ast.KindMethodDeclaration:
		literal = declaration.Parent
	case ast.KindArrowFunction, ast.KindFunctionExpression:
		initializer := declaration
		for initializer.Parent != nil && initializer.Parent.Kind == ast.KindParenthesizedExpression {
			initializer = initializer.Parent
		}
		if initializer.Parent == nil ||
			initializer.Parent.Kind != ast.KindPropertyAssignment ||
			initializer.Parent.AsPropertyAssignment().Initializer != initializer {
			return nil
		}
		literal = initializer.Parent.Parent
	}
	if literal == nil || literal.Kind != ast.KindObjectLiteralExpression {
		return nil
	}
	return literal
}

// hostMemberHolder judges the written value against the member as holder, one type a reaching literal is
// held as, sees it: each of holder's members that has the member, a union's included, must hold the value,
// by the field rule #9dmh4em uses for a method seen as a writable field. A member that doesn't have it
// never reads it. An any or unknown holder can't be judged, and fails closed to main's stop. A value that
// doesn't fit is the one stop that's checkHostMemberWrites' own (Language's must on #fj0vqtf, her h1).
func (lowering *lowering) hostMemberHolder(
	write hostMemberWrite,
	store ir.SetProperty,
	value, holder *checker.Type,
) error {
	members := []*checker.Type{holder}
	if holder.Flags()&checker.TypeFlagsUnion != 0 {
		members = holder.Types()
	}
	for _, member := range members {
		if member.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
			return write.stop
		}
		property := lowering.checker.GetPropertyOfType(member, store.Name)
		if property == nil {
			continue
		}
		slot := lowering.checker.GetTypeOfSymbol(property)
		if !lowering.enumAssignable(value, slot) || !lowering.checker.IsTypeAssignableTo(value, slot) {
			return lowering.notYet(write.target, lowering.hostMemberWriting(write, store)+
				" of a value of type "+
				lowering.checker.TypeToString(value)+
				", which the object, also held as "+
				lowering.checker.TypeToString(member)+
				", can't hold: its "+
				store.Name+
				" there is "+
				lowering.checker.TypeToString(slot))
		}
	}
	return nil
}
