package lower

import (
	"fmt"
	"reflect"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// A tag chooses the interface; its fields remain checked at every read. In .a the tag must tell the
// target from the source: a test every source value passes proves nothing, so .a takes the first test
// a source value can fail and refuses the cast when there is none. .ts keeps the first tag, checked.
func (l *lowering) interfaceCast(
	node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
) (ir.Expression, error) {
	if source.Flags()&checker.TypeFlagsObject == 0 ||
		target.Flags()&checker.TypeFlagsObject == 0 ||
		value.Type() != ir.Object ||
		isClassInstance(target) {
		return nil, nil
	}
	var vacuous *Refused
	for _, property := range l.checker.GetPropertiesOfType(source) {
		field := property.Name
		literal := l.fieldLiteral(target, field)
		if literal == nil ||
			!l.checker.IsTypeAssignableTo(target, source) ||
			l.widened(target, source, map[[2]*checker.Type]bool{}) != nil {
			continue
		}
		allowed, fieldType, constant := l.literalConstant(literal)
		if !constant {
			continue
		}
		if !l.checkedAssertionSource(node) &&
			l.withinLiterals(l.checker.GetTypeOfSymbol(property), []*checker.Type{literal}) {
			if vacuous == nil {
				vacuous = &Refused{
					Where: l.program.Where(node),
					What: "a downcast to " +
						l.checker.TypeToString(target) +
						" whose tag test is vacuous: every " +
						l.checker.TypeToString(source) +
						" has " +
						field +
						" " +
						l.checker.TypeToString(literal),
					Fix: "give " +
						l.checker.TypeToString(target) +
						" a tag of its own in a discriminated union, or build the value as a " +
						l.checker.TypeToString(target) +
						" so the compiler can prove it",
				}
			}
			continue
		}
		if _, viewError := l.view(node, value, source, target); viewError != nil {
			return nil, viewError
		}
		l.viewSources[len(l.viewSources)-1].cast = true
		return ir.CheckedCast{
			Value:         value,
			Field:         field,
			FieldType:     fieldType,
			Allowed:       []ir.Expression{allowed},
			CheckedFields: true,
			Message:       l.castFailure(source, target),
		}, nil
	}
	if vacuous != nil {
		return nil, vacuous
	}
	return nil, nil
}

// withinLiterals is whether every value declared's type admits is one of the allowed literals,
// compared by runtime value as a cast's tag test compares, so the test passes for every one of them: a
// union whose members all are, a literal equal to one (two enums' members sharing a value are equal
// here), an intersection with a member that is, or a type parameter whose constraint is. Any other
// type (string, undefined, an object, unknown, a template) admits a value the test can fail.
func (l *lowering) withinLiterals(declared *checker.Type, allowed []*checker.Type) bool {
	switch {
	case declared.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range declared.Types() {
			if !l.withinLiterals(member, allowed) {
				return false
			}
		}
		return true
	case declared.Flags()&checker.TypeFlagsIntersection != 0:
		for _, member := range declared.Types() {
			if l.withinLiterals(member, allowed) {
				return true
			}
		}
		return false
	case declared.Flags()&checker.TypeFlagsTypeParameter != 0:
		constraint := l.checker.GetBaseConstraintOfType(declared)
		return constraint != nil && constraint != declared && l.withinLiterals(constraint, allowed)
	}
	mask := checker.TypeFlagsStringLiteral | checker.TypeFlagsNumberLiteral | checker.TypeFlagsBooleanLiteral
	if declared.Flags()&mask == 0 {
		return false
	}
	for _, literal := range allowed {
		if literal.Flags()&mask == declared.Flags()&mask &&
			reflect.DeepEqual(literal.AsLiteralType().Value(), declared.AsLiteralType().Value()) {
			return true
		}
	}
	return false
}

// view registers checks by receiver type and member, including nested contracts.
// An unrelated receiver with the same member name does not become a view. Source
// is the type the value had before the view, nil when there's none to name; what
// it already guarantees is read honestly through a wider type (view_widened.go).
// Value is where the view's value enters it, unless a CheckedCast wraps it.
//
// A union target is legacyView's while every field it reads is a scalar. One holding a field legacyView
// can't hold, an array, an object or a field its members store differently, is the strict engine's, the
// road below every other target takes: it builds the union's contract member by member, and a field whose
// contract it can't build takes a descriptor of its own, refused only at a demanded read (#rgrtt32). Two
// builders judging one target drift, so Lower ruled the hand-off on #bvrdq84: legacyView says it with a
// typed answer, never with its words, and has registered nothing when it does, so the strict engine builds
// the view alone. That last is held here, after this view's own source is appended above.
func (l *lowering) view(node *ast.Node, value ir.Expression, source, target *checker.Type) (ir.Expression, error) {
	l.viewSources = append(l.viewSources, viewSource{source: source, target: target, entry: value, node: node})
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		sources, contracts := len(l.viewSources), len(l.result.ViewContracts)
		viewed, handOff, legacyViewError := l.legacyView(node, value, source, target)
		if !handOff {
			return viewed, legacyViewError
		}
		if len(l.viewSources) != sources || len(l.result.ViewContracts) != contracts {
			return nil, fmt.Errorf("%s at %s", unionViewHandOffRegistered, l.program.Where(node))
		}
	}
	fields, viewSchemaError := l.viewSchema(node, source, target)
	if viewSchemaError != nil {
		return nil, viewSchemaError
	}
	if refuseViewElementReadsError := l.refuseViewElementReads(fields); refuseViewElementReadsError != nil {
		return nil, refuseViewElementReadsError
	}
	if l.result.CheckedFields == nil {
		l.result.CheckedFields = map[string]bool{}
	}

	modules, moduleOrderError := l.moduleOrder(l.program.Files()[0])
	if moduleOrderError != nil {
		return nil, moduleOrderError
	}
	getters, viewWalkError := l.viewWalk(node, modules, fields)
	if viewWalkError != nil {
		return nil, viewWalkError
	}
	if len(getters) != 0 {
		l.contractGetters = append(l.contractGetters, contractGetters{origin: value, getters: getters})
	}
	l.result.ViewOrigins = append(l.result.ViewOrigins, value)
	return value, nil
}

// viewWalkWhole is view's walk before the site index (#q1hyhzc): every node of every module, each
// property access asked again. It still judges a view made under a type mapper, which can give an
// access a receiver id no other view asked (viewWalk), and the comparison mode holds the indexed walk
// to it (viewWalkCompared).
func (l *lowering) viewWalkWhole(modules []*ast.SourceFile, fields map[string]bool) ([]*ast.Node, error) {
	var refused error
	var getters []*ast.Node
	var visit ast.Visitor
	visit = func(part *ast.Node) bool {
		if refused != nil {
			return true
		}
		if part.Kind == ast.KindPropertyAccessExpression {
			_, refused = l.judgeViewAccess(part, false)
		}
		if part.Kind == ast.KindElementAccessExpression && ast.IsAssignmentTarget(part) {
			refused = l.judgeViewKeyedWrite(part)
		}
		// A getter named as a contract field is judged by what can reach this view, once lowering
		// is done (refuseReachedContractGetters), never by its name alone (#c7w6j0y).
		if name, named := memberKeyText(part); named && part.Kind == ast.KindGetAccessor && fields[name] {
			getters = append(getters, part)
		}
		if refused == nil {
			part.ForEachChild(visit)
		}
		return refused != nil
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	if refused != nil {
		return nil, refused
	}
	return getters, nil
}

// judgeViewAccessCalls, when a test sets it, counts judgeViewAccess's calls, so a pin holds the indexed walk
// to judging each checked access about once however many views a program makes. It's nil outside that test,
// as viewSiteIndexBuilds is, so production's lowerings share no counter (#715zjph).
var judgeViewAccessCalls atomic.Pointer[atomic.Int64]

// judgeViewAccess is the one judgment both of view's walks make of a property access: whether a checked view
// reaches it, and the refusal that carries, a write's stop where it keeps one overriding an accessor's at one
// access. known is an access the indexed walk already found checked, which a check never stops being. Both walks
// call it so a rule changed here changes in production's walk and the whole walk alike (Lower, #q1hyhzc). A
// write is recorded for the source-slot certificate only at an access found checked, so the indexed walk's skip
// of an access it found unchecked loses no write, and a known one asked again records nothing twice
// (recordSourceSlotWrite finds its target). The indexed walk keeps a checked access's answer and reads it
// back instead of asking again where nothing it reads can move (keepsViewJudgments, #715zjph).
func (l *lowering) judgeViewAccess(part *ast.Node, known bool) (bool, error) {
	if counter := judgeViewAccessCalls.Load(); counter != nil {
		counter.Add(1)
	}
	access := part.AsPropertyAccessExpression()
	if !known && !l.checkedViewReceiverField(part, l.checker.GetTypeAtLocation(access.Expression), part.Name().Text()) {
		return false, nil
	}
	var refused error
	// An accessor slot still needs a conversion the checked read boundary can't emit. An
	// optional slot or receiver is emission's to judge, at the read (unemittableCheckedViewRead).
	if base, _ := l.representation(l.checker.GetTypeAtLocation(access.Expression)); base == ir.Object {
		field := l.checker.GetSymbolAtLocation(part.Name())
		if field != nil &&
			len(l.checker.GetSignaturesOfType(l.checker.GetTypeOfSymbol(field), checker.SignatureKindCall)) == 0 &&
			accessorSymbol(field) {
			refused = l.notYet(part, checkedFieldAliasAccessor)
		}
	}
	if ast.IsAssignmentTarget(part) {
		if symbol := l.checker.GetSymbolAtLocation(part.Name()); symbol != nil {
			of, _ := l.representation(l.checker.GetTypeOfSymbol(symbol))
			if of == ir.Object {
				// Another alias may read the slot at a type the value doesn't fit. A plain write is
				// admitted with its type recorded, and certifySourceSlots checks every read whose type
				// doesn't hold what the slot can; any other write keeps this stop (#2msw6t8). The walk
				// judges every write in the program from types, so the stop is held for the statement
				// nearest the write and given only where that statement is lowered (#5qx6qv4).
				stop := l.notYet(part, "writing a checked object field without its source-slot type certificate")
				if recordSourceSlotWriteError := l.recordSourceSlotWrite(
					part,
					symbol,
					stop,
				); recordSourceSlotWriteError != nil {
					if held := l.holdSourceSlotStop(
						part,
						sourceSlotWriteStatement(part),
						recordSourceSlotWriteError,
					); held != nil {
						refused = held
					}
				}
			} else if sourceSlotScalarWriteError := l.sourceSlotScalarWrite(
				part,
				symbol,
			); sourceSlotScalarWriteError != nil {
				refused = sourceSlotScalarWriteError
			}
		}
	}
	return true, refused
}

// judgeViewKeyedWrite is judgeViewAccess's write guard for a computed write to a fixed object, which stores
// each field its key's literals name (finiteElementWrite, #13p3y0c), so each is judged as the named write
// is. Only setIndex's fixed objects are asked, so an array's or a tuple's element write registers no
// receiver here. Both of view's walks call it, and the indexed walk asks every keyed write each time,
// since its answer reads several names and keyed writes are few.
func (l *lowering) judgeViewKeyedWrite(part *ast.Node) error {
	access := part.AsElementAccessExpression()
	receiver := l.checker.GetTypeAtLocation(access.Expression)
	if base, _ := l.representation(receiver); base != ir.Object || checker.IsTupleType(receiver) {
		return nil
	}
	keyType := l.checker.GetTypeAtLocation(access.ArgumentExpression)
	members := []*checker.Type{keyType}
	if keyType.Flags()&checker.TypeFlagsUnion != 0 {
		members = keyType.Types()
	}
	for _, member := range members {
		name, named := literalKeyName(member)
		if !named || !l.checkedViewReceiverField(part, receiver, name) {
			continue
		}
		if field := l.checker.GetPropertyOfType(l.checker.GetNonNullableType(receiver), name); field != nil {
			if of, _ := l.representation(l.checker.GetTypeOfSymbol(field)); of == ir.Object {
				// Held for the write's nearest statement, as judgeViewAccess's is (#5qx6qv4).
				return l.holdSourceSlotStop(
					part,
					sourceSlotWriteStatement(part),
					l.notYet(part, "writing a checked object field without its source-slot type certificate"),
				)
			} else if sourceSlotScalarWriteError := l.sourceSlotScalarWrite(
				part,
				field,
			); sourceSlotScalarWriteError != nil {
				return sourceSlotScalarWriteError
			}
		}
	}
	return nil
}

const checkedFieldAliasAccessor = "a checked field alias of an accessor"

const checkedFieldAliasNotScalar = "a checked field alias whose field isn't a scalar"

// checkedFieldAliasGap names the first conversion a checked field alias lacks,
// in one order at every site: an optional slot, then an accessor, then a field
// whose representation isn't a plain scalar. Empty means the alias needs none.
func checkedFieldAliasGap(access *ast.PropertyAccessExpression, field *ast.Symbol, scalar bool) string {
	switch {
	case field.Flags&ast.SymbolFlagsOptional != 0 || access.QuestionDotToken != nil:
		return "a checked field alias of an optional field or through ?."
	case accessorSymbol(field):
		return checkedFieldAliasAccessor
	case !scalar:
		return checkedFieldAliasNotScalar
	}
	return ""
}

func interfaceScalar(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if !interfaceScalar(member) {
				return false
			}
		}
		return true
	}
	return proven.Flags()&(checker.TypeFlagsString|checker.TypeFlagsStringLiteral|checker.TypeFlagsNumber|checker.TypeFlagsNumberLiteral|checker.TypeFlagsBoolean|checker.TypeFlagsBooleanLiteral) != 0 &&
		proven.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsIntersection|checker.TypeFlagsTypeParameter) == 0
}

// A finite literal contract is checked as well as its primitive representation.
func (l *lowering) viewLiterals(declared *checker.Type) []ir.Expression {
	if declared.Flags()&checker.TypeFlagsUnion != 0 {
		var allowed []ir.Expression
		for _, member := range declared.Types() {
			values := l.viewLiterals(member)
			if len(values) == 0 {
				return nil
			}
			allowed = append(allowed, values...)
		}
		return allowed
	}
	value, _, known := l.literalConstant(declared)
	if known {
		return []ir.Expression{value}
	}
	return nil
}

func (l *lowering) callableViewContract(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if l.callableViewContract(member) {
				return true
			}
		}
	}
	return len(l.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)) != 0 ||
		len(l.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0
}

// viewSchema registers target's contract's checks, nested contracts included. Source is the type the
// viewed value had before the view, or nil where there's none to name, and decides with the types the
// walk reaches whether a record can be read through it (viewRecordFree).
func (l *lowering) viewSchema(node *ast.Node, source, target *checker.Type) (map[string]bool, error) {
	id, viewContractError := l.viewContract(node, target)
	if viewContractError != nil {
		return nil, viewContractError
	}
	fields := map[string]bool{}
	// A failed whole-object adapter can leave an unsupported descriptor without
	// its fields. Keep those names registered so demanded reads reach the lazy
	// refusal instead of silently reading unchecked storage. Its keys keep the
	// record guard's stop: what an unsupported contract stands for isn't known.
	if contract := l.result.ViewContracts[id-1]; contract.Unsupported != "" {
		if l.result.CheckedFields == nil {
			l.result.CheckedFields = map[string]bool{}
		}
		for _, property := range l.checker.GetPropertiesOfType(target) {
			fields[property.Name] = true
			// Preserve the boundary under receiver-specific registration too.
			l.markCheckedField(ir.CheckedFieldKey(int(target.Id()), property.Name), property.Name, false)
		}
	}
	// The walk names its keys first, so whether a record can be read through the view is judged on
	// every type it reaches before any key is registered.
	type registration struct{ key, name string }
	var registrations []registration
	seen := map[ir.ViewContractID]bool{}
	var visit func(ir.ViewContractID)
	visit = func(id ir.ViewContractID) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		contract := l.result.ViewContracts[id-1]
		for _, field := range contract.Fields {
			fields[field.Name] = true
			for typeID, contractID := range l.result.ViewContractTypes {
				if contractID == id {
					registrations = append(
						registrations,
						registration{ir.CheckedFieldKey(typeID, field.Name), field.Name},
					)
				}
			}
			visit(field.Contract)
		}
		for _, member := range contract.Members {
			visit(member)
		}
		visit(contract.Element)
	}
	visit(id)
	walked := []*checker.Type{target}
	free := true
	for typeID, contractID := range l.result.ViewContractTypes {
		if !seen[contractID] {
			continue
		}
		known := l.viewContractTargets[typeID]
		if known == nil {
			free = false
			break
		}
		walked = append(walked, known)
	}
	free = free && l.viewRecordFree(source, walked)
	for _, each := range registrations {
		l.markCheckedField(each.key, each.name, free)
	}
	return fields, nil
}

// viewRecordFree is whether no record can be the value a view registers checks for (#5d9y3rs, Lower's
// narrow cut on its task): the view's source, and every type its contract walks through, is a type
// record storage can't reach (recordMayReach), with no member any, unknown or a type parameter. Every
// relation from record storage to a fixed type stops at storage ("fixed objects and records have
// different storage"), so a value read through such a view is held in fixed slots at every depth. A
// view with no source to name isn't free, so its keys keep checkRecordGuardedReads' stop.
func (l *lowering) viewRecordFree(source *checker.Type, walked []*checker.Type) bool {
	if !l.recordFreeType(source) {
		return false
	}
	for _, each := range walked {
		if !l.recordFreeType(each) {
			return false
		}
	}
	return true
}

// recordFreeType is whether a value of declared can't be a record: it's none of any, unknown or a type
// parameter, nor has a union or intersection member that is, and recordMayReach rejects it.
func (l *lowering) recordFreeType(declared *checker.Type) bool {
	if declared == nil ||
		declared.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsInstantiable) != 0 {
		return false
	}
	if declared.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range declared.Types() {
			if !l.recordFreeType(member) {
				return false
			}
		}
	}
	return !l.recordMayReach(declared)
}

// unionViewHandOffRegistered is the compiler bug of a legacyView that registered a view source or a contract
// before handing its view to the strict engine, which would then build over checks the hand-off left behind.
const unionViewHandOffRegistered = "compiler bug: a union target's checked view registered checks before handing the view to the strict engine"

// legacyView is the checked view of a union target whose fields are scalars. Its middle answer is the hand-off
// (view, #bvrdq84): true only where its first field loop meets a field it can't hold, given with that loop's
// NotYet, so view builds the view with the strict engine instead. It registers nothing before that answer.
// Every other stop is its own, with the hand-off false.
func (l *lowering) legacyView(
	node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
) (ir.Expression, bool, error) {
	if l.callableViewContract(target) {
		return nil, false, &Refused{
			Where: l.program.Where(node),
			What:  "a checked view with a callable contract",
			Fix:   "prove the callable body rather than asserting its signature",
		}
	}
	// Diagnose unreifiable contracts before temporary backend limitations.
	for _, property := range l.checker.GetPropertiesOfType(target) {
		declared := l.checker.GetTypeOfSymbol(property)
		if l.callableViewContract(declared) {
			return nil, false, &Refused{
				Where: l.program.Where(node),
				What:  "a checked view with callable field " + property.Name,
				Fix:   "prove the callable body rather than asserting its signature",
			}
		}
	}
	fields := map[string]bool{}
	for _, property := range l.checker.GetPropertiesOfType(target) {
		declared := l.checker.GetTypeOfSymbol(property)
		if l.callableViewContract(declared) {
			return nil, false, &Refused{
				Where: l.program.Where(node),
				What:  "a checked view with callable field " + property.Name,
				Fix:   "prove the callable body rather than asserting its signature",
			}
		}
		of, known := l.representation(declared)
		if property.Flags&ast.SymbolFlagsOptional != 0 ||
			!interfaceScalar(declared) ||
			!known ||
			of < ir.Number ||
			of > ir.String {
			return nil, true, l.notYet(
				node,
				"checked view field "+property.Name+" of type "+l.checker.TypeToString(declared),
			)
		}
		fields[property.Name] = true
	}
	modules, moduleOrderError := l.moduleOrder(l.program.Files()[0])
	if moduleOrderError != nil {
		return nil, false, moduleOrderError
	}
	var found error
	var getters []*ast.Node
	var visit ast.Visitor
	visit = func(part *ast.Node) bool {
		if found != nil {
			return true
		}
		// As view's: judged by reach once lowering is done (refuseReachedContractGetters).
		if name, named := memberKeyText(part); named && part.Kind == ast.KindGetAccessor && fields[name] {
			getters = append(getters, part)
		}
		if part.Kind == ast.KindObjectBindingPattern {
			for _, binding := range part.AsBindingPattern().Elements.Nodes {
				name := binding.Name()
				if binding.AsBindingElement().PropertyName != nil {
					name = binding.AsBindingElement().PropertyName
				}
				if name != nil && fields[name.Text()] {
					declared := l.checker.GetTypeAtLocation(binding.Name())
					of, known := l.representation(declared)
					if !known || of < ir.Number || of > ir.String || !interfaceScalar(declared) {
						found = l.notYet(binding, "a checked destructured alias requiring a representation conversion")
					}
				}
			}
		}
		if part.Kind == ast.KindPropertyAccessExpression && l.checkedViewReceiverField(
			part,
			l.checker.GetTypeAtLocation(part.AsPropertyAccessExpression().Expression),
			part.Name().Text(),
		) {
			access := part.AsPropertyAccessExpression()
			if base, _ := l.representation(l.checker.GetTypeAtLocation(access.Expression)); base == ir.Object {
				field := l.checker.GetSymbolAtLocation(part.Name())
				if field != nil && len(
					l.checker.GetSignaturesOfType(l.checker.GetTypeOfSymbol(field), checker.SignatureKindCall),
				) == 0 {
					of, known := l.representation(l.checker.GetTypeOfSymbol(field))
					if gap := checkedFieldAliasGap(access, field, interfaceScalar(l.checker.GetTypeOfSymbol(field)) &&
						known &&
						of >= ir.Number &&
						of <= ir.String); gap != "" {
						if gap == checkedFieldAliasNotScalar {
							gap += " (" + l.checker.TypeToString(l.checker.GetTypeOfSymbol(field)) + ")"
						}
						found = l.notYet(part, gap)
					}
				}
			}
		}
		if found == nil {
			part.ForEachChild(visit)
		}
		return found != nil
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	if found != nil {
		return nil, false, found
	}
	if refuseViewElementReadsError := l.refuseViewElementReads(fields); refuseViewElementReadsError != nil {
		return nil, false, refuseViewElementReadsError
	}
	if len(getters) != 0 {
		l.contractGetters = append(l.contractGetters, contractGetters{origin: value, getters: getters})
	}
	if l.result.CheckedFields == nil {
		l.result.CheckedFields = map[string]bool{}
	}
	// Its fields are scalars, so the target is the one type its contract walks through.
	free := l.viewRecordFree(source, []*checker.Type{target})
	for field := range fields {
		l.markCheckedField(ir.CheckedFieldKey(int(target.Id()), field), field, free)
	}
	return value, false, nil
}

// Nullable receivers read the present object's contract. A generic receiver
// uses its instantiated type, or its constraint when the binder remains rigid.
// Neither operation relates unrelated objects merely because their names match.
func (l *lowering) viewReceiverTypeID(receiver *checker.Type) int {
	return l.viewTypeID(l.viewReceiver(receiver))
}

// viewFieldReceiverTypeID is the one place the id a field read is checked under is
// decided, for the read lowering emits and for every guard that asks whether that
// read is checked (record storage's, the alias refusals, a destructured view, a
// view's lie, a whole copy), so a guard can't ask an id the read isn't checked
// under (Lower, Nov 2). A read takes viewReadReceiverTypeID's routed id. An
// assignment target takes the raw viewReceiverTypeID its write uses, the read half
// of a compound or logical assignment included. A nil node is a read with no
// access of its own: a destructured binding, a view's source, a copied value.
// TestViewReceiverCallersAreClassified holds every caller to a role.
func (l *lowering) viewFieldReceiverTypeID(node *ast.Node, receiver *checker.Type) int {
	var id int
	if node != nil && ast.IsAssignmentTarget(node) {
		id = l.viewReceiverTypeID(receiver)
	} else {
		id = l.viewReadReceiverTypeID(receiver)
	}
	// Whether a record's or a merged class's field name checks it (#9jnjwrw).
	l.plainReceiver(id)
	return id
}

// viewReadReceiverTypeID is a field read's receiver id, viewReceiverTypeID's but
// with a branded supertype intersected only with its supertypes read as that
// supertype (brandedIntersectionReceiver). Only a read is routed: a write keeps
// its receiver's own id, since a write routed to S's checked write checked the
// slot S's view keys, which a value admitted as S needn't have, and stopped where
// Node wrote (Language's y4, Optimizer's ruling, Nov 2). Only
// viewFieldReceiverTypeID calls it.
func (l *lowering) viewReadReceiverTypeID(receiver *checker.Type) int {
	return l.viewTypeID(l.brandedIntersectionReceiver(l.viewReceiver(receiver)))
}

// viewReceiver is the type a receiver's view is keyed by, before its id.
func (l *lowering) viewReceiver(receiver *checker.Type) *checker.Type {
	receiver = l.concrete(receiver)
	if receiver.Flags()&checker.TypeFlagsTypeParameter != 0 {
		if constraint := l.checker.GetBaseConstraintOfType(receiver); constraint != nil {
			receiver = l.concrete(constraint)
		}
	}
	return l.checker.GetNonNullableType(receiver)
}

// viewTypeID is the id a read's view names a type by, kept with its type in viewTypes.
func (l *lowering) viewTypeID(named *checker.Type) int {
	if l.viewTypes == nil {
		l.viewTypes = map[int]*checker.Type{}
	}
	l.viewTypes[int(named.Id())] = named
	return int(named.Id())
}

// A union receiver can carry a checked member's allocation. Preserve that
// boundary for its common field without marking unrelated receiver types. Node
// is the access asked about, or nil for a read with none, and decides the id as
// its read is checked under (viewFieldReceiverTypeID).
func (l *lowering) checkedViewReceiverField(node *ast.Node, receiver *checker.Type, name string) bool {
	id := l.viewFieldReceiverTypeID(node, receiver)
	if l.result.CheckedField(id, name) {
		return true
	}
	receiver = l.checker.GetNonNullableType(l.concrete(receiver))
	if receiver.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range receiver.Types() {
			if l.checkedViewReceiverField(node, member, name) {
				// No view registered this union's key, so no source is known: it keeps the record
				// guard's stop.
				l.markCheckedField(ir.CheckedFieldKey(id, name), name, false)
				return true
			}
		}
	}
	return false
}
