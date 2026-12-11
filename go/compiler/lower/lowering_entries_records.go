package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

// Fold only effect-free strings; a runtime computed key is not a shape proof.
func constantStringKey(written *ast.Node) (string, bool) {
	node := ast.SkipParentheses(written)
	if node.Kind == ast.KindStringLiteral {
		return node.Text(), true
	}
	if node.Kind == ast.KindBinaryExpression && node.AsBinaryExpression().OperatorToken.Kind == ast.KindPlusToken {
		left, leftConstant := constantStringKey(node.AsBinaryExpression().Left)
		right, rightConstant := constantStringKey(node.AsBinaryExpression().Right)
		return left + right, leftConstant && rightConstant
	}
	return "", false
}

func (lowering *lowering) enumerationInModule(module *ast.SourceFile) bool {
	return lowering.enumerationMethodsInModule(module, false)
}

func (lowering *lowering) enumerationMethodsInModule(module *ast.SourceFile, valuesOnly bool) bool {
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression {
			callee := ast.SkipParentheses(node.AsCallExpression().Expression)
			if callee.Kind == ast.KindPropertyAccessExpression &&
				lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "Object") {
				name := callee.Name().Text()
				found = found || name == "entries" || name == "values" || !valuesOnly && name == "keys"
			}
		}
		return node.ForEachChild(visit)
	}
	module.AsNode().ForEachChild(visit)
	return found
}

// The declaration alone does not promise a runtime dictionary. Ordinary closed
// literal origins stay fixed; indexed writes below explicitly select record storage.
func (lowering *lowering) enumerationIndexSignature(node *ast.Node) bool {
	if !lowering.enumerationInModule(ast.GetSourceFileOfNode(node).AsSourceFile()) {
		return false
	}
	signature := node.AsIndexSignatureDeclaration()
	return len(signature.Parameters.Nodes) == 1 &&
		signature.Parameters.Nodes[0].AsParameterDeclaration().Type != nil &&
		signature.Parameters.Nodes[0].AsParameterDeclaration().Type.Kind == ast.KindStringKeyword
}

// Reassigned origins are never guessed. Const aliases can still mutate their
// object: those writes select record storage and invalidate unchecked enumeration.
func (lowering *lowering) entriesLiteralOrigin(written *ast.Node, depth int) *ast.Node {
	if written == nil || depth > 32 {
		return nil
	}
	node := ast.SkipParentheses(written)
	if node.Kind == ast.KindObjectLiteralExpression {
		return node
	}
	if node.Kind == ast.KindAsExpression && ast.IsConstTypeReference(node.AsAsExpression().Type) {
		return lowering.entriesLiteralOrigin(node.AsAsExpression().Expression, depth+1)
	}
	// satisfies leaves its operand the value it was, of the type it had (Adamic.md#casts.upcast-and-satisfies).
	if node.Kind == ast.KindSatisfiesExpression {
		return lowering.entriesLiteralOrigin(node.AsSatisfiesExpression().Expression, depth+1)
	}
	if !ast.IsIdentifier(node) {
		return nil
	}
	symbol := lowering.symbol(node)
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return nil
	}
	declaration := symbol.Declarations()[0]
	if declaration.Kind != ast.KindVariableDeclaration || declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
		return nil
	}
	return lowering.entriesLiteralOrigin(declaration.AsVariableDeclaration().Initializer, depth+1)
}

// entriesRecordLiteral says whether literal is a record: a const's initializer that the program writes through by a
// string key. Its answer is the program's and the checker's alone, so a lowering keeps it per literal, and every later
// ask reads that: object.go asks it for every object literal it lowers, and each walk read the whole program
// (#pv935yw). The walk's moduleOrder of the program's first file sets cyclicModules and provenModuleReads, the same
// state every ask set before, so an ask that reads the memo leaves standing what it would have set again.
func (lowering *lowering) entriesRecordLiteral(literal *ast.Node) bool {
	if answer, ok := lowering.entriesRecords[literal]; ok {
		return answer
	}
	answer := lowering.entriesRecordLiteralWalk(literal)
	if lowering.entriesRecords == nil {
		lowering.entriesRecords = map[*ast.Node]bool{}
	}
	lowering.entriesRecords[literal] = answer
	return answer
}

func (lowering *lowering) entriesRecordLiteralWalk(literal *ast.Node) bool {
	parent := literal.Parent
	for parent != nil && (parent.Kind == ast.KindAsExpression ||
		parent.Kind == ast.KindSatisfiesExpression ||
		parent.Kind == ast.KindParenthesizedExpression) {
		parent = parent.Parent
	}
	if parent == nil || parent.Kind != ast.KindVariableDeclaration || parent.Parent.Flags&ast.NodeFlagsConst == 0 {
		return false
	}
	contextual := lowering.slotType(literal)
	indexed := contextual != nil && len(lowering.checker.GetIndexInfosOfType(contextual)) != 0
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return false
	}
	written := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindBinaryExpression &&
			ast.IsAssignmentOperator(node.AsBinaryExpression().OperatorToken.Kind) {
			target := ast.SkipParentheses(node.AsBinaryExpression().Left)
			var receiver *ast.Node
			if target.Kind == ast.KindElementAccessExpression {
				receiver = target.AsElementAccessExpression().Expression
			}
			if target.Kind == ast.KindPropertyAccessExpression {
				receiver = target.AsPropertyAccessExpression().Expression
			}
			if receiver != nil &&
				lowering.entriesLiteralOrigin(receiver, 0) == literal &&
				(indexed || lowering.entriesStringIndexed(receiver)) {
				written = true
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return written
}

func (lowering *lowering) entriesRecordWrite(target, valueNode *ast.Node) ([]ir.Statement, bool, error) {
	var receiver *ast.Node
	var keyNode *ast.Node
	key, known := "", false
	if target.Kind == ast.KindElementAccessExpression {
		access := target.AsElementAccessExpression()
		receiver, keyNode = access.Expression, access.ArgumentExpression
		key, known = constantStringKey(keyNode)
	} else {
		receiver = target.AsPropertyAccessExpression().Expression
		key, known = target.Name().Text(), true
	}
	origin := lowering.entriesLiteralOrigin(receiver, 0)
	if origin == nil || !lowering.entriesRecordLiteral(origin) {
		return nil, false, nil
	}
	if !known ||
		key == "__proto__" ||
		strings.ContainsRune(key, 0) ||
		strings.HasPrefix(key, "#") ||
		key == iteratorSlot {
		return nil, true, lowering.notYet(target, "an indexed record write without a plain constant data key")
	}
	object, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	value, expressionError := lowering.expression(valueNode)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value.Type() != ir.Number &&
		value.Type() != ir.String &&
		value.Type() != ir.Boolean &&
		value.Type() != ir.Union {
		return nil, true, lowering.notYet(target, "a record write outside scalar storage")
	}
	return []ir.Statement{ir.SetProperty{
		Object: object,
		Name:   key,
		Value:  fit(value, ir.Union),
		Define: true,
		Record: true,
		Site:   lowering.writeSite(receiver),
	}}, true, nil
}

func (lowering *lowering) enumerationDescriptorRefusal(node *ast.Node) error {
	if node.Kind != ast.KindGetAccessor &&
		node.Kind != ast.KindSetAccessor &&
		node.Kind != ast.KindComputedPropertyName {
		return nil
	}
	if !lowering.enumerationMethodsInModule(ast.GetSourceFileOfNode(node).AsSourceFile(), true) {
		return nil
	}
	if node.Kind == ast.KindComputedPropertyName {
		if lowering.checker.GetTypeAtLocation(
			node.AsComputedPropertyName().Expression,
		).Flags()&checker.TypeFlagsESSymbolLike == 0 {
			return nil
		}
		return &Refused{
			Where: lowering.program.Where(node),
			What:  "Object enumeration with symbol keys",
			Fix:   "use own string-keyed data properties",
		}
	}
	return &Refused{
		Where: lowering.program.Where(node),
		What:  "Object enumeration with a getter or accessor",
		Fix:   "use own data properties",
	}
}

func init() {
	refusalRules.register(700, "enumerationDescriptorRefusal", (*lowering).enumerationDescriptorRefusal)
}

// entriesProgramHasRecords says whether any object literal in the program is a record. It's one answer per program,
// kept on the lowering after its first ask (#pv935yw).
func (lowering *lowering) entriesProgramHasRecords() bool {
	if !lowering.entriesProgramRecordsKnown {
		lowering.entriesProgramRecords, lowering.entriesProgramRecordsKnown = lowering.entriesProgramRecordsWalk(), true
	}
	return lowering.entriesProgramRecords
}

func (lowering *lowering) entriesProgramRecordsWalk() bool {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return true
	}
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindObjectLiteralExpression && lowering.entriesRecordLiteral(node) {
			found = true
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return found
}

func (lowering *lowering) entriesStringIndexed(receiver *ast.Node) bool {
	for _, info := range lowering.checker.GetIndexInfosOfType(lowering.checker.GetTypeAtLocation(receiver)) {
		if info.KeyType().Flags()&checker.TypeFlagsStringLike != 0 {
			return true
		}
	}
	return false
}

// A parameter or replaced binding cannot establish which allocation must grow.
// Keep those writes outside this first record-origin implementation.
func (lowering *lowering) enumerationIndexedWriteRefusal(node *ast.Node) error {
	if node.Kind != ast.KindBinaryExpression ||
		!ast.IsAssignmentOperator(node.AsBinaryExpression().OperatorToken.Kind) {
		return nil
	}
	target := ast.SkipParentheses(node.AsBinaryExpression().Left)
	var receiver *ast.Node
	if target.Kind == ast.KindPropertyAccessExpression {
		receiver = target.AsPropertyAccessExpression().Expression
	}
	if target.Kind == ast.KindElementAccessExpression {
		receiver = target.AsElementAccessExpression().Expression
	}
	if receiver != nil && lowering.recordElement(lowering.checker.GetTypeAtLocation(receiver)) != nil {
		return nil // Dictionary writes carry their own named-slot and cycle proofs.
	}
	if receiver == nil ||
		!lowering.entriesStringIndexed(receiver) ||
		lowering.entriesLiteralOrigin(receiver, 0) != nil {
		return nil
	}
	return lowering.notYet(node, "an indexed mutation without a closed const literal origin")
}

func init() {
	refusalRules.register(600, "enumerationIndexedWriteRefusal", (*lowering).enumerationIndexedWriteRefusal)
}

// A record is a table behind one slot, never a fixed shape, so a plain union or maybe field read of
// one would find no field (the runtime stops it: object.c's adamic_refuse_record_fixed_read). In a
// program with records, such a read lowers only when no record can be its receiver: not one of the
// types records are held as (rule b), not a type one of them is assignable to (rule c, which covers
// a record passed through a parameter, a generic or a union member, and the reverse, which covers a
// record narrowed to a subtype or an intersection), and not a field a checked view registered, since
// a record reaches a fixed type through a view (rule a, checkRecordGuardedReads). Rule (a) stops only a
// field some view a record may reach registered: one whose source, or a type its contract walks through,
// recordMayReach doesn't reject, or one with no source to name (viewRecordFree, #5d9y3rs). A view rooted
// at a type no record reaches reads fixed slots at every depth, since storage refuses every relation from
// a record to a fixed type, so tsc's parent.parent.phaseModifier through a Node downcast lowers. Today
// (a) and (b) are implied by (c) and have no witness of their own; they are kept so a new entrance fails
// closed.
type recordGuardedRead struct {
	node           *ast.Node
	receiverTypeId int
	name           string
}

// entriesRecordStorageTypes are the types the program holds its record literals as, each once. Freshness
// belongs to the literal expression at its own position, never to a stored value, so a literal's fresh type is
// never one: a fresh `{}` is exact, and its "no" against every receiver that declares a property proved nothing
// (Adamic's ruling on #ny0c3gb, with Adamic.md#shapes.optional-widening, Adamic.md#shapes.optional-widening-end-state
// and Adamic.md#classes.literal-never-instance). A stored literal is seen only through the places that hold it
// (entriesRecordHandles), and where none holds it as anything more specific than itself, it's held as its own regular
// widened type, so a literal whose holding place goes unnamed fails closed.
//
// The list holds only each literal's own holding places, never the later hops a value takes (a parameter and a
// return, an assignment, a binding element, a spread copy). Two guards stand for those hops, and they don't cover
// the same roads. First, the empty object type is every record's implicit source (recordEmptyObject): any value
// can be seen as `{}` and then as whatever `{}` is assignable to, so typesMayReach answers "may reach" for every
// receiver `{}` reaches, whatever hop the `{}` sits at (Language's t1 on #ny0c3gb: Held to `{}` to an all-optional
// Read). Second, every other hop that drops a field stands on its own relation site: a structural source seen as
// a type with an optional field it doesn't declare is refused (adamic/no-optional-widening,
// Adamic.md#shapes.optional-widening), and a read of that field through such a view is checked
// (Adamic.md#shapes.optional-widening-end-state). Language's W road is the second guard's alone: `{ a: string; b:
// number }` seen as `{ b: number }`, then as `{ b: number; a?: number }`, which `{}` doesn't reach (b is required).
// Adamic.md#shapes.optional-widening misses an `object` source until #1q9w1yf lands, so until then the two guards leave
// that road open between them. Today a record seen as any fixed type, `{}` and W included, stops first at the storage
// NotYet ("fixed objects and records have different storage"), so neither guard is what a record road meets yet (Codex
// 01a1c13c measured each of Language's roads there); they stand for when it lowers.
func (lowering *lowering) entriesRecordStorageTypes() []*checker.Type {
	if lowering.entriesRecordTypesKnown {
		return lowering.entriesRecordTypes
	}
	lowering.entriesRecordTypesKnown = true
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return nil
	}
	seen := map[*checker.Type]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindObjectLiteralExpression && lowering.entriesRecordLiteral(node) {
			handles := lowering.entriesRecordHandles(node)
			for _, handle := range handles {
				if !seen[handle] {
					seen[handle] = true
					lowering.entriesRecordTypes = append(lowering.entriesRecordTypes, handle)
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return lowering.entriesRecordTypes
}

// entriesRecordHandles are the types of the places that hold literal, as the checker types each place after
// instantiation: the target of each `as` it's asserted to (the cast itself is judged by the cast rules), and the
// slot of the place it's written into, when that place is a declared variable (one with a type annotation), a
// parameter, a property, an element, an argument or a return. These hold nothing: `satisfies T`, whose operand
// stays the type it had (Adamic.md#casts.upcast-and-satisfies), `as const`, which keeps the literal's own type, a
// variable with no annotation, which takes the literal's own type, and a slot that's a type parameter or otherwise
// instantiable, or has such a member (instantiableMember), such as a generic's parameter before inference, since
// `f<T>(x: T)` holds `{}` as the T inferred for it. Any other place is one this can't name, and holds nothing
// either. Where no handle names the literal, or one was dropped, its own regular widened type stands beside
// the rest, mapped as the handles are.
//
// The walk relates declarations, so it meets a type parameter of a declaration around the literal uninstantiated,
// and relates it as unknown (Adamic's ruling on #ny0c3gb, 16:12:33Z). Related as a rigid T it would fail open:
// tsc's core.ts holds a MapLike<T | undefined> record inside a generic, and a receiver such as
// `{ label: string; size?: number }` relates to that in neither direction, though the record each instantiation
// makes may reach it. Seen as MapLike<unknown>, the receiver's implicit index signature relates it.
func (lowering *lowering) entriesRecordHandles(literal *ast.Node) []*checker.Type {
	var handles []*checker.Type
	held := literal
	for held.Parent != nil && (held.Parent.Kind == ast.KindAsExpression ||
		held.Parent.Kind == ast.KindSatisfiesExpression ||
		held.Parent.Kind == ast.KindParenthesizedExpression) {
		held = held.Parent
		if held.Kind == ast.KindAsExpression && !ast.IsConstTypeReference(held.AsAsExpression().Type) {
			handles = append(handles, lowering.checker.GetTypeFromTypeNode(held.AsAsExpression().Type))
		}
	}
	holder := held.Parent
	holds := false
	if holder != nil {
		switch holder.Kind {
		case ast.KindVariableDeclaration, ast.KindParameter, ast.KindPropertyDeclaration:
			holds = holder.Type() != nil
		case ast.KindPropertyAssignment, ast.KindArrayLiteralExpression, ast.KindReturnStatement:
			holds = true
		case ast.KindArrowFunction:
			holds = holder.Body() == held
		case ast.KindCallExpression, ast.KindNewExpression:
			for _, argument := range holder.Arguments() {
				holds = holds || argument == held
			}
		default:
			// A holder this doesn't name (an assignment's right side, a binding default, a conditional arm, a
			// `??` or `||` right side, a spread) holds the literal as its slot where it has one, never narrower
			// than the slot (Language's should on #ny0c3gb: `{ a: string }` reaches less than the Rec it's
			// written into). Only where there's no slot does the literal's own type stand alone.
			holds = lowering.slotType(held) != nil
		}
	}
	if holds {
		handles = append(handles, lowering.slotType(held))
	}
	var parameters []*checker.Type
	for around := literal.Parent; around != nil; around = around.Parent {
		if ast.IsFunctionLike(around) && around.FunctionLikeData() != nil ||
			around.Kind == ast.KindClassDeclaration ||
			around.Kind == ast.KindClassExpression ||
			around.Kind == ast.KindInterfaceDeclaration ||
			around.Kind == ast.KindTypeAliasDeclaration {
			for _, parameter := range around.TypeParameters() {
				parameters = append(parameters, lowering.checker.GetTypeAtLocation(parameter.Name()))
			}
		}
	}
	// Where no handle names the literal, or one it has was dropped below, the literal is also held as its own
	// regular widened type, so a place this can't relate fails closed rather than going unrelated.
	// The literal's regular type, freshness taken off by the checker's own rule, then widened: never fresh, so
	// never the exact `{}` whose "no" this whole list exists to avoid (Compiler's condition on e831758b).
	own := lowering.checker.GetWidenedType(
		regularTypeOfObjectLiteral(lowering.checker, lowering.checker.GetTypeAtLocation(literal)),
	)
	if len(parameters) > 0 {
		unknowns := make([]*checker.Type, len(parameters))
		for index := range unknowns {
			unknowns[index] = lowering.checker.GetUnknownType()
		}
		mapper := newTypeMapper(parameters, unknowns)
		for index, handle := range handles {
			if handle != nil {
				handles[index] = instantiateType(lowering.checker, handle, mapper)
			}
		}
		own = instantiateType(lowering.checker, own, mapper)
	}
	kept := handles[:0]
	dropped := false
	for _, handle := range handles {
		if handle != nil && !instantiableMember(handle) {
			kept = append(kept, handle)
		} else {
			dropped = true
		}
	}
	if len(kept) == 0 || dropped {
		// Still instantiable after the mapping (a `this` type, say), it's `{}`: every record's implicit
		// source already answers for that, and a nil here would relate nothing.
		switch {
		case own != nil && own.ObjectFlags()&checker.ObjectFlagsFreshLiteral != 0:
			// Never by the checker's rule; if it ever were, `{}` relates to more than any fresh type does.
			if empty := lowering.recordEmptyObject(); empty != nil {
				kept = append(kept, empty)
			}
		case own != nil && !instantiableMember(own):
			kept = append(kept, own)
		}
	}
	return kept
}

// instantiableMember says whether `subjectType` is instantiable, a type parameter among them, or a union or
// intersection with such a member anywhere (`T | undefined`), which entriesRecordHandles holds no handle. It sees a
// handle once the type parameters of the declarations around the literal are unknown, so what it drops is what that
// mapping left instantiable.
func instantiableMember(subjectType *checker.Type) bool {
	if subjectType.Flags()&checker.TypeFlagsInstantiable != 0 {
		return true
	}
	if subjectType.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range subjectType.Types() {
			if instantiableMember(member) {
				return true
			}
		}
	}
	return false
}

// recordMayReach says whether a record could be the receiver of a field read whose receiver has
// this type. Unknown fails closed: an unconstrained type parameter, any and unknown may be a record.
func (lowering *lowering) recordMayReach(receiver *checker.Type) bool {
	return lowering.typesMayReach(receiver, lowering.entriesRecordStorageTypes(), true, 0)
}

// recordEmptyObject is the type `{}`, every record's implicit source (entriesRecordStorageTypes), one per
// lowering. The checker exports no empty object type, so it's the `{}` in the library's
// `type NonNullable<T> = T & {}`, which the checker types as its one empty type literal, the type a program
// that writes `{}` sees. Nil when the library declares no such `{}`, and typesMayReach then fails closed.
func (lowering *lowering) recordEmptyObject() *checker.Type {
	if lowering.emptyObjectKnown {
		return lowering.emptyObject
	}
	lowering.emptyObjectKnown = true
	symbol := lowering.checker.GetGlobalSymbol("NonNullable", ast.SymbolFlagsTypeAlias, nil)
	if symbol == nil {
		return nil
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind != ast.KindTypeAliasDeclaration ||
			declaration.Type() == nil ||
			declaration.Type().Kind != ast.KindIntersectionType {
			continue
		}
		for _, member := range declaration.Type().AsIntersectionTypeNode().Types.Nodes {
			if member.Kind == ast.KindTypeLiteral && len(member.AsTypeLiteralNode().Members.Nodes) == 0 {
				lowering.emptyObject = lowering.checker.GetTypeFromTypeNode(member)
				return lowering.emptyObject
			}
		}
	}
	return nil
}

// typesMayReach says whether a value made as one of sources could be the receiver of a field read
// whose receiver has this type, records saying the sources are records' (an enumeration's own storage
// type is one too). Unknown fails closed, as recordMayReach says.
func (lowering *lowering) typesMayReach(receiver *checker.Type, sources []*checker.Type, records bool, depth int) bool {
	if receiver == nil || depth > 8 {
		return true
	}
	if receiver.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return true
	}
	if receiver.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range receiver.Types() {
			if member.Flags()&checker.TypeFlagsNullable == 0 &&
				lowering.typesMayReach(member, sources, records, depth+1) {
				return true
			}
		}
		return false
	}
	if receiver.Flags()&checker.TypeFlagsIntersection != 0 {
		for _, member := range receiver.Types() {
			if lowering.typesMayReach(member, sources, records, depth+1) {
				return true
			}
		}
	}
	if receiver.Flags()&checker.TypeFlagsInstantiable != 0 {
		if concrete := lowering.concrete(receiver); concrete != nil && concrete != receiver {
			return lowering.typesMayReach(concrete, sources, records, depth+1)
		}
		return lowering.typesMayReach(lowering.checker.GetBaseConstraintOfType(receiver), sources, records, depth+1)
	}
	if records && lowering.enumerationRecordStorageType(receiver) {
		return true
	}
	// A record can be seen as `{}` and then as any type `{}` is assignable to, whatever its handles say
	// (entriesRecordStorageTypes' first guard), so that's asked once of each object or intersection member.
	if records && receiver.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) != 0 {
		if empty := lowering.recordEmptyObject(); empty == nil || lowering.checker.IsTypeAssignableTo(empty, receiver) {
			return true
		}
	}
	// Both ways: a record seen as a wider type, and a record narrowed to a narrower one (a predicate,
	// a discriminant), arrive alike.
	for _, source := range sources {
		if source == receiver ||
			lowering.checker.IsTypeAssignableTo(source, receiver) ||
			lowering.checker.IsTypeAssignableTo(receiver, source) {
			return true
		}
	}
	return false
}

// A bare-name CheckedFields entry stands for a record's field (readiness's markRecord) or a field a
// class merged with an interface promises without initializing (mergedFieldRead), and keeps every read
// and write of that name checked. plainReceiver records, for the receiver type a read or a write is
// checked under, that no value of it can be either (#9jnjwrw): no record and no merged class is
// assignable to it or it to them, by the same fail-closed walk as recordMayReach. The proof is the
// type's alone, never a claim that a value is a class instance: TypeScript is structural, so an object
// literal can stand where a class is declared, and a class type is plain only when no record and no
// merged class can be one. ir.Program.CheckedField then leaves such a receiver's reads unchecked by a
// bare name; a view member's own key still checks it.
func (lowering *lowering) plainReceiver(id int) {
	if lowering.plainAsked[id] {
		return
	}
	if lowering.plainAsked == nil {
		lowering.plainAsked = map[int]bool{}
	}
	lowering.plainAsked[id] = true
	if _, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0]); moduleOrderError != nil {
		return // Unknown fails closed: the record and merged class types are the modules'.
	}
	receiver := lowering.viewTypes[id]
	if receiver == nil ||
		lowering.recordMayReach(receiver) ||
		lowering.typesMayReach(receiver, lowering.mergedClassInstanceTypes(), false, 0) {
		return
	}
	if lowering.result.PlainReceivers == nil {
		lowering.result.PlainReceivers = ir.SortedMap[int, bool]{}
	}
	lowering.result.PlainReceivers[id] = true
}

// mergedClassInstanceTypes are the instance types of the program's classes merged with an interface.
func (lowering *lowering) mergedClassInstanceTypes() []*checker.Type {
	if lowering.mergedClassTypesKnown {
		return lowering.mergedClassTypes
	}
	lowering.mergedClassTypesKnown = true
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return nil // plainReceiver proves nothing without the modules.
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindClassDeclaration && lowering.mergedClass(node) == node {
			lowering.mergedClassTypes = append(
				lowering.mergedClassTypes,
				lowering.checker.GetTypeAtLocation(node.Name()),
			)
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return lowering.mergedClassTypes
}

// checkRecordGuardedReads runs once lowering has registered every checked view: a read admitted
// beside records stays NotYet when a view a record may reach registered its field, since that's how a
// record reaches a fixed type the checker can't otherwise see.
func (lowering *lowering) checkRecordGuardedReads() error {
	for _, read := range lowering.recordGuardedReads {
		if lowering.firstLinkSkips(read.node) {
			continue
		}
		if lowering.recordReachedField(read.receiverTypeId, read.name) {
			return lowering.notYet(read.node, "a union or optional field read in a program with record storage")
		}
	}
	return nil
}

// recordReachedField is ir.Program.CheckedField's question, less the keys only record-free views
// registered (markCheckedField's checkedFieldRecordFree): a key added any other way, or by any one view
// a record may reach, still answers yes.
func (lowering *lowering) recordReachedField(receiverTypeId int, name string) bool {
	if key := ir.CheckedFieldKey(
		receiverTypeId,
		name,
	); lowering.result.CheckedFields[key] && !lowering.checkedFieldRecordFree[key] {
		return true
	}
	return lowering.result.CheckedFields[name] &&
		!lowering.result.PlainReceivers[receiverTypeId] &&
		!lowering.checkedFieldRecordFree[name]
}

// weakFieldRead is a union or optional field read, in a .ts file, whose receiver a record may be. tsc
// lets a record be assigned to a weak type (every field optional) whatever its value type, so a
// record's table can arrive where a fixed object's slot is read, and a slot read of it would be wrong.
// The receiver's storage decides as the read runs, in a helper that takes the receiver once
// (weak_field_read). A fixed object reads its slot as any field read does (fixedFieldRead). A record
// reads its key, an absent one undefined as Node reads it, and the value is held to the field's type
// by the check every record read takes (recordReadDeclared), so a string under a field of 1 | 2 stops
// there, named, and is never read as a number. Class instances and Errors read by name.
// Other heaps stop loudly by name and never reach the slot read. A nullish receiver under ?.
// reads undefined, as the slot read does. A field held as a Union takes a membership check on
// the record branch. The object keyword holds any non-primitive by tag (Nov 30, #facf3me).
// Where a member has no tag that proves its shape, as with arrays, tuples and fixed objects,
// the read stays NotYet unless only a test consumes the value: a position
// named by truthinessOnly, or === or !== against a literal null or the global undefined. The record's
// value is then used unheld, since the test uses its own tag and contents and a key read runs no code
// (Adamic.md#classes.method-truthiness-read, applied on #x71hrrs). Storage and value sites are counted separately by
// --explain-checks.
func (lowering *lowering) weakFieldRead(
	node *ast.Node,
	object ir.Expression,
	name string,
	of ir.Type,
	optional bool,
) (ir.Expression, error) {
	builder := lowering.libraryArrayBuilder([]ir.Expression{object})
	// The helper's index is reserved now, so a helper the record's check makes takes the next one, as
	// expression.go's prefix_update reserves its own.
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "weak_field_read", Returns: of})
	receiver := builder.read(builder.parameters[0])
	slot, fixedFieldReadError := lowering.fixedFieldRead(node, receiver, name, of, optional)
	if fixedFieldReadError != nil {
		return nil, fixedFieldReadError
	}
	// The fixed read runs only where the storage test found no record, so a record that writes a field
	// of this name mustn't make it a checked view read (readiness keeps view data for a record's field
	// names, CheckedField's bare name), which a fixed object's optional field can't be emitted as.
	switch read := slot.(type) {
	case ir.Property:
		read.NotRecord = true
		slot = read
	case ir.Unwrap:
		property, isProperty := read.Value.(ir.Property)
		if !isProperty {
			return nil, lowering.notYet(node, "a union or optional field read in a program with record storage")
		}
		property.NotRecord = true
		read.Value = property
		slot = read
	default:
		return nil, lowering.notYet(node, "a union or optional field read in a program with record storage")
	}
	stored := ir.RecordCall{
		Method:    "get",
		Arguments: []ir.Expression{receiver, ir.StringConstant{Index: lowering.constant(name)}},
		Element:   ir.Union,
		Returns:   ir.Union,
	}
	here := lowering.checker.GetTypeAtLocation(node)
	record, recordReadDeclaredError := lowering.recordReadDeclared(node, stored, here)
	if recordReadDeclaredError != nil {
		return nil, recordReadDeclaredError
	}
	// For a boxed field recordReadDeclared leaves the get unchecked. Hold its value to the
	// union at this read: a write through a record's index signature may have stored any tag.
	if _, unchecked := record.(ir.RecordCall); unchecked {
		record = nil
		if slot.Type() == ir.Union {
			record = lowering.weakUnionRecordRead(node, stored, here)
		}
	}
	valueStatus := "checked"
	if record == nil && slot.Type() == stored.Type() && (truthinessOnly(node) || lowering.nullishComparisonOnly(node)) {
		record = stored
		valueStatus = "test-only"
	}
	if record == nil || record.Type() != slot.Type() {
		// A method has no value road even if the record arm were representable.
		if lowering.weakReadMayNameMethod(node, name) {
			return nil, lowering.weakPrototypeMethod(node, name)
		}
		return nil, lowering.notYet(node, "a union or optional field read in a program with record storage")
	}
	// What the receiver turned out to be, named, for the stop.
	kind := builder.local("kind", ir.Number)
	found := ir.Expression(ir.StringConstant{Index: lowering.constant("another value")})
	for _, other := range []struct {
		kind int
		name string
	}{
		{ir.UnknownUndefined, "undefined"},
		{ir.UnknownNull, "null"},
		{ir.UnknownNumber, "a number"},
		{ir.UnknownBoolean, "a boolean"},
		{ir.UnknownString, "a string"},
		{ir.UnknownError, "an Error"},
		{ir.UnknownInstance, "a class instance"},
		{ir.UnknownStaticClass, "a class"},
		{ir.UnknownArray, "an array"},
		{ir.UnknownFunction, "a function"},
		{ir.UnknownCollection, "a Map or a Set"},
		{ir.UnknownTypedArray, "a typed array"},
	} {
		found = ir.Conditional{Condition: ir.Binary{
			Operator: ir.Equal,
			Left:     builder.read(kind),
			Right:    ir.NumberConstant{Value: float64(other.kind)},
		}, WhenTrue: ir.StringConstant{Index: lowering.constant(other.name)}, WhenNot: found, Of: ir.String}
	}
	seen := lowering.checker.TypeToString(
		lowering.checker.GetNonNullableType(
			lowering.checker.GetTypeAtLocation(node.AsPropertyAccessExpression().Expression),
		),
	)
	message := ir.Concat{Parts: []ir.Expression{
		ir.StringConstant{Index: lowering.constant("field read failed: " +
			recordReadExpression(node) +
			" reads " +
			seen +
			" storage; expected a fixed object or a record, found ")},
		found,
	}}
	storage := []ir.Statement{
		ir.Declare{Local: kind, Value: ir.UnknownKind{Value: fit(receiver, ir.Union)}},
		ir.If{Condition: ir.Binary{
			Operator: ir.NotEqual,
			Left:     builder.read(kind),
			Right:    ir.NumberConstant{Value: ir.UnknownObject},
		}, Then: []ir.Statement{ir.Panic{Message: message}}},
		ir.If{Condition: ir.RecordStorage{Value: receiver}, Then: []ir.Statement{ir.Return{Value: record}}},
	}
	if optional {
		// ?. asks nothing of an absent receiver: the slot read gives undefined for it.
		storage = []ir.Statement{
			ir.If{Condition: ir.Unary{Operator: ir.Not, Operand: ir.IsUndefined{Value: receiver}}, Then: storage},
		}
	}
	builder.body = append(builder.body, storage...)
	builder.body = append(builder.body, ir.Return{Value: slot})
	lowering.result.Functions[builder.function] = ir.Function{
		Name:       "weak_field_read",
		Parameters: builder.parameters,
		Returns:    slot.Type(),
		Body:       builder.body,
	}
	lowering.weakHeapReads = append(
		lowering.weakHeapReads,
		weakHeapRead{node: node, function: builder.function, kind: kind, optional: optional},
	)
	lowering.result.PlaceholderChecks = append(lowering.result.PlaceholderChecks, ir.PlaceholderCheck{
		Origin: "record storage",
		Use:    "weak field read storage",
		Path:   sourceExpression(node),
		Where:  lowering.program.Where(node),
		Status: "checked",
	})
	lowering.result.PlaceholderChecks = append(lowering.result.PlaceholderChecks, ir.PlaceholderCheck{
		Origin: "record storage",
		Use:    "weak field read record value",
		Path:   sourceExpression(node),
		Where:  lowering.program.Where(node),
		Status: valueStatus,
	})
	return ir.Call{Function: builder.function, Arguments: builder.arguments, Returns: slot.Type()}, nil
}

// weakUnionMembershipTag names the runtime test for member, or returns empty when none proves it.
// The object keyword's test is exact (Adamic, Nov 30, #facf3me): a value that fails it got under its key
// by one of Adamic.md#records.declared-keys's two roads. One is a computed-key or index-signature write. The other is
// an index-signature type seen as a type declaring a narrower property, a Record<string, number> holding
// imports: 5 passed where imports?: object is declared, which tsc accepts with no cast. Today that second
// road stops at compile time on the storage relation ("fixed objects and records have different
// storage"), so lifting that relation asks this question again: its stop here is then :303's read check.
func weakUnionMembershipTag(member *checker.Type) string {
	flags := member.Flags()
	switch {
	case flags&checker.TypeFlagsNonPrimitive != 0:
		return "object"
	case flags&checker.TypeFlagsNull != 0:
		return "null"
	case flags&checker.TypeFlagsUndefined != 0:
		return "undefined"
	case flags&(checker.TypeFlagsString|checker.TypeFlagsStringLiteral) != 0:
		return "string"
	case flags&(checker.TypeFlagsNumber|checker.TypeFlagsNumberLiteral) != 0:
		return "number"
	case flags&(checker.TypeFlagsBoolean|checker.TypeFlagsBooleanLiteral) != 0:
		return "boolean"
	default:
		return ""
	}
}

// weakUnionMembersTestable checks every member before the lowering allocates a helper.
func weakUnionMembersTestable(members []*checker.Type) bool {
	for _, member := range members {
		if weakUnionMembershipTag(member) == "" {
			return false
		}
	}
	return true
}

// weakUnionRecordRead returns nil if any member lacks a runtime membership test.
func (lowering *lowering) weakUnionRecordRead(node *ast.Node, stored ir.Expression, here *checker.Type) ir.Expression {
	concrete := lowering.concrete(here)
	field := lowering.checker.GetSymbolAtLocation(node.Name())
	if field == nil {
		return nil
	}
	var members []*checker.Type
	switch {
	case concrete.Flags()&checker.TypeFlagsUnion != 0:
		members = concrete.Types()
	case concrete.Flags()&checker.TypeFlagsNonPrimitive != 0:
		members = []*checker.Type{concrete}
	default:
		return nil
	}
	if !weakUnionMembersTestable(members) {
		return nil
	}
	declared := lowering.concrete(lowering.checker.GetTypeOfSymbol(field))
	builder := lowering.libraryArrayBuilder([]ir.Expression{stored})
	value := builder.read(builder.parameters[0])
	tag := builder.local("tag", ir.String)
	builder.body = append(builder.body, ir.Declare{Local: tag, Value: ir.TypeOf{Value: value}})
	matches := ir.Expression(ir.BooleanConstant{Value: false})
	openNumber := lowering.tagHoldsAnyNumber(concrete)
	isTag := func(name string) ir.Expression {
		return ir.Binary{
			Operator: ir.Equal,
			Left:     builder.read(tag),
			Right:    ir.StringConstant{Index: lowering.constant(name)},
		}
	}
	for _, member := range members {
		var test ir.Expression
		name := weakUnionMembershipTag(member)
		switch name {
		case "null":
			test = ir.IsNull{Value: value}
		case "undefined":
			// A ?. may add undefined for the receiver. That alone doesn't admit a missing key.
			if !lowering.includesUndefined(declared) {
				continue
			}
			test = ir.IsUndefined{Value: value}
		case "object":
			nonNull := ir.Unary{Operator: ir.Not, Operand: ir.IsNull{Value: value}}
			object := ir.Binary{Operator: ir.And, Left: isTag("object"), Right: nonNull}
			test = ir.Binary{Operator: ir.Or, Left: object, Right: isTag("function")}
		case "string", "number", "boolean":
			test = isTag(name)
			if literal, of, known := lowering.literalConstant(member); known && (of != ir.Number || !openNumber) {
				equal := ir.Binary{Operator: ir.Equal, Left: ir.Narrow{Value: value, To: of}, Right: literal}
				test = ir.Binary{Operator: ir.And, Left: test, Right: equal}
			}
		default:
			return nil
		}
		matches = ir.Binary{Operator: ir.Or, Left: matches, Right: test}
	}
	named := lowering.checker.TypeToString(declared)
	found := ir.Conditional{
		Condition: ir.IsNull{Value: value},
		WhenTrue:  ir.StringConstant{Index: lowering.constant("null")},
		WhenNot:   builder.read(tag),
		Of:        ir.String,
	}
	message := ir.Concat{Parts: []ir.Expression{
		ir.StringConstant{Index: lowering.constant("field read failed: " +
			recordReadExpression(node) +
			" is not a " +
			named +
			"; expected " +
			named +
			", found ")},
		found,
		ir.StringConstant{Index: lowering.constant(", which a computed-key or index-signature write may have stored")},
	}}
	builder.body = append(builder.body, ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: matches},
		Then:      []ir.Statement{ir.Panic{Message: message}},
	})
	return builder.finish("weak_union_record_member", value)
}
