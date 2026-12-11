package lower

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// In .a, a declared property's type can't lie through an index signature (#npqr3sx, Adamic's ruling
// on #bq3fvdt). A record that declares a property narrower than its index signature's values, as
// interface Options { outFile?: string; [name: string]: string | number | undefined } does, keeps
// outFile a string only while nothing writes a number under its name, and tsc lets three roads do it:
//   - A wider view: Options seen as { [name: string]: string | number | undefined } can be written 3
//     under outFile. widened holds the declared property invariant against the view's index signature.
//   - A dictionary seen as Options: its entry under outFile, whatever it holds, is read as a string.
//     widened holds the dictionary's values against each declared property they'd be read through.
//   - A write through a key that isn't one literal, options[name] = 3 or { [name]: 3 }, which tsc
//     checks against the index signature alone. Only the value written can land under a declared
//     property, so the value is judged as written into it: refused when a declared property can't
//     take it (declaredKeyMisfit), and otherwise as recordNamedWrite judges it, by the whole registry
//     with the property's type as its slot (namedWriteStop), refused or not yet as that says.
//   - A type argument: Options bound to T extends Dict is seen as Dict wherever the generic's body
//     sees T, which no view site outside it shows (Language's n05 on #npqr3sx). Each binding
//     typeArgumentBindings finds is judged against its constraint as a view is (declaredKeyBinding).
// .ts keeps the checked read instead (recordReadType), which stops loudly at the declared read.
//
// What this rule leaves to stops before it (#npqr3sx, probed on 8f6c3dac): only a string index signature
// is judged, since a numeric or a patterned one ([i: number], [k: `data-${string}`]) is NotYet at its
// interface as dictionary storage, and Object.assign never writes into a record (NotYet, "Object.assign
// on a record"). Whichever change lifts either stop owes this rule that key kind, or the assign road, in
// the same change. delete through a non-literal key is #p9jj9jg's.

// declaredKeysFix is what each of the refusals offers.
const declaredKeysFix = "give the record no declared keys, or write the declared property by its name"

// recordDeclaredKeyRefusal refuses, in .a, a write that can store a wider value under a declared
// property through the index signature, and a view widened finds reaching one, a type argument bound
// to its constraint included. It runs before recordStorageView (2000), whose not yet would otherwise
// name the same view a storage gap, and refuses only these views: every other view keeps the stop it
// had.
func (lowering *lowering) recordDeclaredKeyRefusal(node *ast.Node) error {
	if !strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
		return nil
	}
	if declaredKeyWriteError := lowering.declaredKeyWrite(node); declaredKeyWriteError != nil {
		return declaredKeyWriteError
	}
	lowering.declaredKeys = true
	defer func() { lowering.declaredKeys = false }()
	if typeArgumentBindingsError := lowering.typeArgumentBindings(
		node,
		lowering.declaredKeyBinding,
	); typeArgumentBindingsError != nil {
		return typeArgumentBindingsError
	}
	if source, target := lowering.recordViewSite(node); source != nil {
		// recordStorageView's own site and its own relation: the whole value seen as the slot, a
		// fresh array's elements and all, so the view is named where that rule would name it.
		own := lowering.checker.GetTypeAtLocation(source)
		if found := lowering.widened(
			own,
			target,
			map[[2]*checker.Type]bool{},
		); found != nil && found.declaredKey != "" {
			return lowering.wideningRefusal(node, own, target, found)
		}
	}
	// Every other view site refuseWidening judges: a shorthand property, a spread, a branch's implied
	// target. Only its declared-key refusals are this rule's; the rest it makes again at 3100.
	var refused *Refused
	if stringWideningRefusalError := lowering.stringWideningRefusal(
		node,
	); errors.As(stringWideningRefusalError, &refused) && refused.Fix == declaredKeysFix {
		return stringWideningRefusalError
	}
	return nil
}

func init() {
	refusalRules.register(1975, "recordDeclaredKeyRefusal", (*lowering).recordDeclaredKeyRefusal)
}

// declaredKeyWrite refuses a write through a key that isn't one literal, into a record with a
// writable index signature, of a value a declared property it can land under can't take
// (declaredKeyMisfit), and judges any other value as recordNamedWrite does in .ts (namedWriteStop):
// the registry with each declared property's type as its slot refuses it or stops it not yet, and a
// value only the optional undefined keeps from a property (undefined under outFile?) is not yet. The
// writes are an element access written to (by =, a compound assignment, ++, a destructuring target
// or a for-in or for-of head), and an object literal's computed name, whose entry is written as the
// literal is made, into its own type and the type it's written into. Where the value written isn't
// one expression's, there's no value for the registry to judge, so it's not yet unless its type is
// each declared property's type itself (writtenWholly): a compound assignment's or an increment's is
// what the operator makes, and a destructuring target's or a loop head's whatever the index
// signature holds.
func (lowering *lowering) declaredKeyWrite(node *ast.Node) error {
	var key *ast.Node
	var receivers []*checker.Type
	var value *ast.Node
	var written *checker.Type
	switch node.Kind {
	case ast.KindElementAccessExpression:
		if !ast.IsAssignmentTarget(node) {
			return nil
		}
		access := node.AsElementAccessExpression()
		key = access.ArgumentExpression
		receivers = []*checker.Type{lowering.checker.GetTypeAtLocation(access.Expression)}
		value, written = lowering.writtenValue(node)
	case ast.KindComputedPropertyName:
		member := node.Parent
		if member == nil ||
			member.Parent == nil ||
			member.Parent.Kind != ast.KindObjectLiteralExpression ||
			ast.IsAssignmentTarget(member.Parent) {
			return nil
		}
		// { outFile: 'a', [name]: 3 } is itself a record declaring outFile, whatever it's written into.
		key = node.AsComputedPropertyName().Expression
		receivers = []*checker.Type{lowering.checker.GetTypeAtLocation(member.Parent)}
		if contextual := lowering.slotType(member.Parent); contextual != nil {
			receivers = append(receivers, contextual)
		}
		if member.Kind == ast.KindPropertyAssignment {
			value = member.AsPropertyAssignment().Initializer
			written = lowering.checker.GetTypeAtLocation(value)
		}
	default:
		return nil
	}
	names, single := lowering.writtenNames(key)
	if single {
		return nil
	}
	for _, receiver := range receivers {
		for _, member := range lowering.definedMembers(lowering.checker.GetNonNullableType(receiver)) {
			for _, info := range lowering.checker.GetIndexInfosOfType(member) {
				if info.KeyType().Flags() != checker.TypeFlagsString || info.IsReadonly() {
					continue
				}
				stored := written
				if stored == nil {
					stored = info.ValueType()
				}
				if property, bounded := lowering.declaredKeyMisfit(member, stored, names); bounded {
					return lowering.recordStorageBounded(
						node,
						stored,
						lowering.checker.GetNonMissingTypeOfSymbol(property),
					)
				} else if property != nil {
					return &Refused{
						Where: lowering.program.Where(
							node,
						),
						What: "a write into a record with declared properties through a key that is not one literal, " +
							"of a value a declared property it can land under cannot take (" +
							lowering.checker.TypeToString(stored) +
							" written into " +
							lowering.checker.TypeToString(member) +
							" by " +
							sourceExpression(key) +
							": " +
							property.Name() +
							" is declared " +
							lowering.checker.TypeToString(lowering.checker.GetTypeOfSymbol(property)) +
							")",
						Fix: declaredKeysFix,
					}
				}
				if value == nil {
					if property := lowering.writtenWholly(member, stored, names); property != nil {
						return lowering.notYet(
							node,
							"a write into a record with declared properties through a key that is not one literal, "+
								"of no one expression's value, whose type isn't declared property "+
								property.Name()+
								"'s type itself",
						)
					}
					continue
				}
				if namedWriteStopError := lowering.namedWriteStop(
					node,
					member,
					value,
					names,
				); namedWriteStopError != nil {
					return namedWriteStopError
				}
			}
		}
	}
	return nil
}

// writtenNames is the names a key can be: single when it's one literal, or a value of one literal's
// type, whose write tsc checks against the property it names, or which lands in the index signature
// under a name no declared property takes. Otherwise it's each name a union of literals can be, or
// the name strings joined by + fold to (constantStringKey), which tsc types as string and doesn't
// check, so ["" + "constructor"] is judged as constructor is; or nil, when it can be any name.
func (lowering *lowering) writtenNames(key *ast.Node) (map[string]bool, bool) {
	unwrapped := ast.SkipParentheses(key)
	if unwrapped.Kind == ast.KindStringLiteral ||
		unwrapped.Kind == ast.KindNoSubstitutionTemplateLiteral ||
		unwrapped.Kind == ast.KindNumericLiteral {
		return nil, true
	}
	proven := lowering.checker.GetTypeAtLocation(unwrapped)
	if proven.Flags()&(checker.TypeFlagsStringLiteral|checker.TypeFlagsNumberLiteral|
		checker.TypeFlagsUniqueESSymbol) != 0 {
		return nil, true
	}
	if folded, known := constantStringKey(unwrapped); known {
		return map[string]bool{folded: true}, false
	}
	if proven.Flags()&checker.TypeFlagsUnion == 0 {
		return nil, false
	}
	names := map[string]bool{}
	for _, member := range proven.Types() {
		switch {
		case member.Flags()&checker.TypeFlagsStringLiteral != 0:
			name, isString := member.AsLiteralType().Value().(string)
			if !isString {
				// Invariant: the checker holds a string literal type's value as a Go string.
				panic(fmt.Sprintf("lower: a string literal key holds a %T", member.AsLiteralType().Value()))
			}
			names[name] = true
		case member.Flags()&checker.TypeFlagsNumberLiteral != 0:
			names[strconv.FormatFloat(reflect.ValueOf(member.AsLiteralType().Value()).Float(), 'f', -1, 64)] = true
		default:
			return nil, false
		}
	}
	return names, false
}

// declaredKeyMisfit is the first declared property of receiver, of those names holds when it's given,
// that a value of type written can't be written under in .a: one tsc's own relation doesn't take, its
// optional undefined included, one the record's one storage can't hold as the property does, or a
// readonly one. These are namedWriteStop's own checks, the ones no rule at a direct write judges, but
// for the optional undefined: undefined under an optional property, which may hold it, is left to
// namedWriteStop, not yet as in .ts. bounded reports that the storage comparison stopped at
// typeNesting's bound, which is not yet rather than a misfit (#fzx0j5z).
func (lowering *lowering) declaredKeyMisfit(
	receiver, written *checker.Type,
	names map[string]bool,
) (misfit *ast.Symbol, bounded bool) {
	for _, property := range lowering.checker.GetPropertiesOfType(receiver) {
		if names != nil && !names[property.Name()] {
			continue
		}
		if walk := newRecordStorageWalk(); lowering.checker.IsReadonlySymbol(property) ||
			!lowering.checker.IsTypeAssignableTo(written, lowering.checker.GetTypeOfSymbol(property)) ||
			!lowering.sameRecordStorage(written, lowering.checker.GetNonMissingTypeOfSymbol(property), walk) {
			return property, walk.bounded
		}
	}
	return nil, false
}

// writtenWholly is the first declared property of receiver, of those names holds when it's given, whose
// type a value of type written, its literals at their base type, isn't itself, or nil. It judges a write
// whose value is no one expression, which the registry has nothing to run over.
func (lowering *lowering) writtenWholly(receiver, written *checker.Type, names map[string]bool) *ast.Symbol {
	widened := checker.CheckerGetBaseTypeOfLiteralType(lowering.checker, lowering.checker.GetWidenedType(written))
	for _, property := range lowering.checker.GetPropertiesOfType(receiver) {
		if names != nil && !names[property.Name()] {
			continue
		}
		if to := lowering.checker.GetNonMissingTypeOfSymbol(
			property,
		); widened != to || !lowering.sameKeeping(widened, to, map[[2]*checker.Type]bool{}) {
			return property
		}
	}
	return nil
}

// writtenValue is what an assignment or an increment writes into its target: the right side of =, or
// of ??=, ||= or &&=, which write it if they write, and its type; or no node and the type of what an
// arithmetic compound assignment or ++ makes; or neither, when the target isn't one's.
func (lowering *lowering) writtenValue(target *ast.Node) (*ast.Node, *checker.Type) {
	outer := target
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	switch {
	case parent == nil:
		return nil, nil
	case parent.Kind == ast.KindBinaryExpression &&
		parent.AsBinaryExpression().Left == outer &&
		ast.IsAssignmentOperator(parent.AsBinaryExpression().OperatorToken.Kind):
		switch parent.AsBinaryExpression().OperatorToken.Kind {
		case ast.KindEqualsToken, ast.KindQuestionQuestionEqualsToken, ast.KindBarBarEqualsToken,
			ast.KindAmpersandAmpersandEqualsToken:
			return parent.AsBinaryExpression().Right, lowering.checker.GetTypeAtLocation(
				parent.AsBinaryExpression().Right,
			)
		}
		return nil, lowering.checker.GetTypeAtLocation(parent)
	case parent.Kind == ast.KindPrefixUnaryExpression || parent.Kind == ast.KindPostfixUnaryExpression:
		return nil, lowering.checker.GetTypeAtLocation(parent)
	}
	return nil, nil
}

// declaredNarrower is the first property declares has, but those skip names, that can't hold a value
// of type value: written under its name through an index signature, value would break it.
func (lowering *lowering) declaredNarrower(declares, value *checker.Type, skip func(name string) bool) *ast.Symbol {
	for _, property := range lowering.checker.GetPropertiesOfType(declares) {
		if skip != nil && skip(property.Name()) {
			continue
		}
		declared := lowering.checker.GetTypeOfSymbol(property)
		if !lowering.checker.IsTypeAssignableTo(value, declared) || !lowering.enumAssignable(value, declared) {
			return property
		}
	}
	return nil
}

// declaredKeyWidened is the declared property an index signature reaches when a value of type from is
// seen as type to, in either direction, or nil:
//   - from declares it, and to's writable index signature can write under its name what it can't
//     hold. A copy (fresh) only reads from's properties, and isn't judged this way.
//   - to declares it, from's index signature (readonly too, since this direction only reads) holds
//     what it can't hold, and from doesn't declare it, or skip names it as written after a spread.
func (lowering *lowering) declaredKeyWidened(from, to *checker.Type, skip map[string]bool, fresh bool) *widening {
	// The view's own writable string index signature, never its storage: a Pick of a record is stored as
	// the record (#6c4swvt G1), but its type has no index signature to write through.
	for _, info := range lowering.checker.GetIndexInfosOfType(to) {
		if fresh ||
			info.KeyType().Flags() != checker.TypeFlagsString ||
			info.IsReadonly() ||
			lowering.libraryIndexSignature(to) {
			continue
		}
		viewDeclares := func(name string) bool { return lowering.checker.GetPropertyOfType(to, name) != nil }
		if property := lowering.declaredNarrower(from, info.ValueType(), viewDeclares); property != nil {
			return &widening{
				source:      lowering.checker.GetTypeOfSymbol(property),
				target:      info.ValueType(),
				declaredKey: property.Name(),
			}
		}
	}
	for _, info := range lowering.checker.GetIndexInfosOfType(from) {
		if info.KeyType().Flags() != checker.TypeFlagsString {
			continue
		}
		sourceDeclares := func(
			name string,
		) bool {
			return skip[name] || lowering.checker.GetPropertyOfType(from, name) != nil
		}
		if property := lowering.declaredNarrower(to, info.ValueType(), sourceDeclares); property != nil {
			return &widening{
				source:      info.ValueType(),
				target:      lowering.checker.GetTypeOfSymbol(property),
				declaredKey: property.Name(),
				dictionary:  true,
			}
		}
	}
	return nil
}

// libraryIndexSignature reports whether a type's index signature is the library's own, a parameter
// of Object.values or Object.entries, which reads the record it's handed.
func (lowering *lowering) libraryIndexSignature(proven *checker.Type) bool {
	for _, info := range lowering.checker.GetIndexInfosOfType(lowering.concrete(proven)) {
		if declaration := info.Declaration(); declaration != nil &&
			load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return true
		}
	}
	return false
}

// declaredKeyBinding judges a type argument a site binds to its type parameter's constraint, as
// instantiated there (typeArgumentBindings), by the declared-key rule both ways (widened, with
// declaredKeys set), keeping only a declared-key finding: Opts bound to T extends Dict lets the generic
// see Opts as Dict, write a number under name through it, and return or keep it so (Language's n05,
// n26, n27 and n28). A binding that can't be read is not yet under a constraint with a writable string
// index signature, since what it binds could be a record with declared properties seen through it.
// Any other finding is no declared-key one, and is left to the rules that judge it.
func (lowering *lowering) declaredKeyBinding(binding typeArgumentBinding) error {
	if binding.argument == nil {
		if lowering.recordElement(lowering.checker.GetBaseConstraintOfType(binding.constraint)) != nil {
			return lowering.notYet(binding.site, "a generic instantiation whose type argument for "+
				lowering.checker.TypeToString(binding.parameter)+
				", constrained to "+
				lowering.checker.TypeToString(binding.constraint)+
				", can't be read")
		}
		return nil
	}
	found := lowering.widened(binding.argument, binding.constraint, map[[2]*checker.Type]bool{})
	if found == nil || found.declaredKey == "" {
		return nil
	}
	bound := lowering.checker.TypeToString(binding.argument) +
		" as " +
		lowering.checker.TypeToString(binding.parameter) +
		", constrained to " +
		lowering.checker.TypeToString(binding.constraint)
	if found.dictionary {
		return &Refused{
			Where: lowering.program.Where(
				binding.site,
			),
			What: "a dictionary bound as a type argument whose constraint reads it through a declared property " +
				"narrower than its values (" +
				bound +
				": " +
				found.declaredKey +
				" is declared " +
				lowering.checker.TypeToString(found.target) +
				", and the index signature holds " +
				lowering.checker.TypeToString(found.source) +
				")",
			Fix: declaredKeysFix,
		}
	}
	return &Refused{
		Where: lowering.program.Where(
			binding.site,
		),
		What: "a type argument with declared properties bound to a type parameter constrained to a wider index " +
			"signature, which can write under a declared property what it does not hold (" +
			bound +
			": " +
			found.declaredKey +
			" is declared " +
			lowering.checker.TypeToString(found.source) +
			", and the index signature holds " +
			lowering.checker.TypeToString(found.target) +
			")",
		Fix: declaredKeysFix,
	}
}

// declaredKeyRefusal is a declared-key widening's refusal: one reason for each direction. A view found
// in one branch of a conditional names that branch's type (viewed), not the conditional's own, which
// tsc reduced to the wider side (Language's n24).
func (lowering *lowering) declaredKeyRefusal(node *ast.Node, own, contextual *checker.Type, found *widening) error {
	shown := own
	if found.viewed != nil {
		shown = found.viewed
	}
	if found.dictionary {
		return &Refused{
			Where: lowering.program.Where(node),
			What: "a dictionary read through a declared property narrower than its values (" +
				lowering.checker.TypeToString(shown) +
				" seen as " +
				lowering.checker.TypeToString(contextual) +
				": " +
				found.declaredKey +
				" is declared " +
				lowering.checker.TypeToString(found.target) +
				", and the index signature holds " +
				lowering.checker.TypeToString(found.source) +
				")",
			Fix: declaredKeysFix,
		}
	}
	return &Refused{
		Where: lowering.program.Where(
			node,
		),
		What: "a value with declared properties seen through a wider index signature, which can write under a " +
			"declared property what it does not hold (" +
			lowering.checker.TypeToString(shown) +
			" seen as " +
			lowering.checker.TypeToString(contextual) +
			": " +
			found.declaredKey +
			" is declared " +
			lowering.checker.TypeToString(found.source) +
			", and the index signature holds " +
			lowering.checker.TypeToString(found.target) +
			")",
		Fix: declaredKeysFix,
	}
}
