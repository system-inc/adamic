package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// checkRangeUnionReads is the table's pass, once lowering is done: every stopping expression, and every field
// write (a SetProperty, a statement), whose operand is held as a Union that may be a range type's value, is
// NotYet, at the function or the statement of Main holding it (stopWhere), since the IR keeps no node for it. A
// program with no NodeArray layout, or none of whose types was held as a range type's Union, has no such operand,
// and the pass reads nothing.
//
// Any lowering but a first-link one stops at the first finding. A first-link one gathers every finding of the run
// and goes on past each (firstLinkFindings), so firstLinkPass traps them together and the pass runs once for them all,
// not once for each, as checkViewWidenedReads does (#wavembw wall 12 A, Compiler's ruling). Trapping only stubs code,
// so a run again finds nothing new where a trap took its code away, and it runs again once whenever it found
// anything: a finding in code no trap takes away, a helper a live unit still uses (to_string_hint on tsc), is met
// there again, and firstLinkPass counts it as a repeat passed over rather than leaving it recorded once and unseen.
func (lowering *lowering) checkRangeUnionReads() error {
	if !lowering.rangeUnionsHeld || !lowering.rangeArraysPresent() {
		return nil
	}
	operands := &rangeOperands{lowering: lowering}
	var refused error
	var gathered firstLinkFindings
	inspect := func(where string, site stopSite) func(node any) bool {
		return func(node any) bool {
			if refused != nil {
				return false
			}
			var stopped []ir.Expression
			road := ""
			switch node := node.(type) {
			case ir.SetProperty:
				stopped, road = []ir.Expression{node.Object}, "a write of field "+node.Name
			case ir.Expression:
				stopped, road = rangeUnionStopped(node), rangeUnionRoad(node)
			}
			for _, operand := range stopped {
				if operand != nil && operand.Type() == ir.Union && operands.held(operand) {
					stop := &NotYet{Where: lowering.stopWhere(site), What: road +
						" in " +
						where +
						", whose operand may be a range type's value held as a union, where a NodeArray may stand for it"}
					if !lowering.firstLinkTraps {
						refused = stop
						return false
					}
					gathered.add(stop)
					return false
				}
			}
			return true
		}
	}
	for index, statement := range lowering.result.Main {
		walk(statement, inspect("the program's body", stopSite{function: -1, statement: index}))
	}
	for index, function := range lowering.result.Functions {
		walk(function.Body, inspect("function "+function.Name, stopSite{function: index, statement: -1}))
	}
	if refused != nil {
		return refused
	}
	if len(gathered.stops) != 0 {
		gathered.rerun = true
	}
	return gathered.stopError()
}

// noteRangeField adds a field name a range type's value is read from.
func (lowering *lowering) noteRangeField(name string) {
	if lowering.rangeFields == nil {
		lowering.rangeFields = map[string]bool{}
	}
	lowering.rangeFields[name] = true
}

// rangeFieldNamed is whether a field of this name may hold a range type's value: one some declaration in the
// program's files gives a type holding a range type, a type parameter's included (holdsRangeUnion), or one
// property read as one (noteRangeField). Every file the program holds is walked once, never the bundled
// library or the prelude (load.Program.SourceFiles): a property declared, an object literal's property, a
// constructor's parameter property, a getter, and each property a concrete mapped type gives. A computed
// name holding one may be any name, and so may every name in a lowering with no program to walk.
func (lowering *lowering) rangeFieldNamed(name string) bool {
	if !lowering.rangeFieldsKnown && lowering.program == nil {
		lowering.rangeFieldsKnown, lowering.rangeFieldsAny = true, true
	}
	if !lowering.rangeFieldsKnown {
		lowering.rangeFieldsKnown = true
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			switch node.Kind {
			case ast.KindPropertySignature, ast.KindPropertyDeclaration, ast.KindPropertyAssignment,
				ast.KindShorthandPropertyAssignment, ast.KindGetAccessor:
				lowering.noteRangeFieldDeclaration(node)
			case ast.KindParameter:
				if parameterProperty(node) {
					lowering.noteRangeFieldDeclaration(node)
				}
			case ast.KindMappedType:
				// Its names come from its keys, which no declaration spells. A generic one gives none until
				// it's instantiated, and a read of an instance's field is noted where property lowers it.
				for _, property := range lowering.checker.GetPropertiesOfType(
					lowering.checker.GetTypeFromTypeNode(node),
				) {
					if lowering.holdsRangeUnion(lowering.checker.GetTypeOfSymbol(property)) {
						lowering.noteRangeField(property.Name())
					}
				}
			}
			node.ForEachChild(visit)
			return false
		}
		for _, file := range lowering.program.SourceFiles() {
			file.AsNode().ForEachChild(visit)
		}
	}
	return lowering.rangeFieldsAny || lowering.rangeFields[name]
}

// noteRangeFieldDeclaration notes a property declaration's name when its type holds a range type.
func (lowering *lowering) noteRangeFieldDeclaration(node *ast.Node) {
	symbol := lowering.checker.GetSymbolOfDeclaration(node)
	if symbol == nil || !lowering.holdsRangeUnion(lowering.checker.GetTypeOfSymbol(symbol)) {
		return
	}
	name := node.Name()
	switch {
	case name == nil || name.Kind == ast.KindComputedPropertyName:
		lowering.rangeFieldsAny = true
	case name.Kind == ast.KindIdentifier || name.Kind == ast.KindPrivateIdentifier:
		lowering.noteRangeField(lowering.fieldName(name))
	default:
		lowering.noteRangeField(name.Text())
	}
}
