package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// sidewaysView is whether a cast whose cause is castSideways, an object target the source isn't a supertype of, is a
// checked view of the target over the source (Adamic's head A on #b5w3ycg N4): tsc's
// `(diagnostic as DiagnosticMessageChain).next` of a DiagnosticRelatedInformation, at utilities.ts:2485. It's the
// overlap view's sideways twin (overlapViewCast), with no test at the cast: a read of a field the source declares is
// checked as a view's read is, at the read, and a read of a target-only field is a read by name of the value's own slot
// (view_target_only.go), so an absent one reads undefined and a present one of another type stops there.
//
// The proof wants each of these, and keeps castSideways' stop where one fails:
//   - source and target are each one plain object a view reads field by field (plainViewObject): no class instance,
//     index signature, call or construct signature, array, tuple or union;
//   - every field of the target is a data field, and so is each one the source holds of the same name, never a method
//     or an accessor;
//   - every required field of the target is one the source declares, at a type that relates either way (the read
//     checks it, as a view's read does), and every field the source lacks is optional;
//   - no write through the view can store what the source's own fields can't hold (widened): a write stays NotYet
//     there, naming the field, as overlapViewCast's does.
//
// Then every target-only name must pass head A's gate (targetOnlyGate), and a name that doesn't is the cast's NotYet,
// in the gate's words. A target-only field whose read hands back a mutable array is judged again once lowering is done
// (admitTargetOnlyArrays), which keeps its read's stop unless the gate holds at the field's own type.
//
// In .a the proof is the same, and keptCheckDowncastRefusal (1950) refuses it with the narrowing .a writes, as it
// refuses every view a cast makes there; only .ts keeps the checked view.
func (l *lowering) sidewaysView(node *ast.Node, source, target *checker.Type) (bool, error) {
	if !l.plainViewObject(source) || !l.plainViewObject(target) {
		return false, nil
	}
	const notData = ast.SymbolFlagsMethod | ast.SymbolFlagsGetAccessor | ast.SymbolFlagsSetAccessor
	targetOnly := []string{}
	for _, viewed := range l.checker.GetPropertiesOfType(target) {
		if viewed.Flags&notData != 0 || accessorSymbol(viewed) {
			return false, nil
		}
		inside := l.checker.GetPropertyOfType(source, viewed.Name)
		if inside == nil {
			if viewed.Flags&ast.SymbolFlagsOptional == 0 {
				return false, nil
			}
			targetOnly = append(targetOnly, viewed.Name)
			continue
		}
		if inside.Flags&notData != 0 || accessorSymbol(inside) {
			return false, nil
		}
		read, held := l.checker.GetTypeOfSymbol(viewed), l.checker.GetTypeOfSymbol(inside)
		if !l.checker.IsTypeAssignableTo(read, held) && !l.checker.IsTypeAssignableTo(held, read) {
			return false, nil
		}
	}
	from, to := l.checker.TypeToString(source), l.checker.TypeToString(target)
	if found := l.widened(source, target, map[[2]*checker.Type]bool{}); found != nil {
		return false, l.notYet(node, "a checked view of "+to+" over "+from+", which "+to+" doesn't extend, that could write "+from+" a field it can't hold")
	}
	for _, name := range targetOnly {
		if words := l.targetOnlyGate(source, name, nil); words != "" {
			return false, l.notYet(node, "a checked view of "+to+" over "+from+", which "+to+" doesn't extend, whose field "+name+" a read by name can't answer as Node does, "+words)
		}
	}
	return true, nil
}

// sidewaysViewCast lowers the cast sidewaysView proved: the view, as overlapViewCast makes it, of a value held as an
// object. castProof proved the types' half, so it never answers nil without an error.
func (l *lowering) sidewaysViewCast(node *ast.Node, value ir.Expression, source, target *checker.Type) (ir.Expression, error) {
	if value.Type() != ir.Object {
		return nil, l.notYet(node, "a checked view of "+l.checker.TypeToString(target)+" over "+l.checker.TypeToString(source)+" held as other than an object")
	}
	return l.view(node, value, source, target)
}
