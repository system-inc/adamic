package lower

import (
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

type weakHeapRead struct {
	node     *ast.Node
	function int
	kind     int
	optional bool
}

func (l *lowering) weakErrorStack(node *ast.Node) error {
	return l.notYet(node, "a weak field read of stack on an Error")
}

// Name the unsupported read where written, before a later Error argument
// meets the existing view restriction. The relation itself is unchanged.
func (l *lowering) refuseWeakErrorStack(node *ast.Node) error {
	if node.Kind != ast.KindPropertyAccessExpression || node.Name().Text() != "stack" ||
		!strings.HasSuffix(l.program.FileName(ast.GetSourceFileOfNode(node)), ".ts") || l.inheritedLibraryMember(node) {
		return nil
	}
	receiver := node.AsPropertyAccessExpression().Expression
	of, known := l.representation(l.checker.GetTypeAtLocation(node))
	if known && (of == ir.Union || of.IsMaybe()) && l.entriesProgramHasRecords() &&
		l.recordMayReach(l.checker.GetTypeAtLocation(receiver)) && l.errorMayHide(receiver) {
		return l.weakErrorStack(node)
	}
	return nil
}

func init() { refusalRules.register(3310, "refuseWeakErrorStack", (*lowering).refuseWeakErrorStack) }

func (l *lowering) weakPrototypeMethod(node *ast.Node, name string) error {
	return l.notYet(node, "a weak field read of prototype method "+name+" as a value")
}

// When the record arm itself is unsupported, a directly assignable class
// method can still explain why the named read has no value representation.
func (l *lowering) weakReadMayNameMethod(node *ast.Node, name string) bool {
	receiver := node.AsPropertyAccessExpression().Expression
	view := l.concrete(l.checker.GetTypeAtLocation(receiver))
	for _, class := range l.declaredClasses() {
		if !l.checker.IsTypeAssignableTo(class, view) {
			continue
		}
		if member := l.checker.GetPropertyOfType(
			class,
			name,
		); member != nil && member.Flags&ast.SymbolFlagsMethod != 0 {
			return true
		}
	}
	return false
}

// Finish once class layouts and getter bodies are known. Insert the new
// returns inside the receiver guard and before the storage panic.
func (l *lowering) finishWeakHeapReads() error {
	if len(l.weakHeapReads) == 0 {
		return nil
	}
	// The graph numbers a copy, leaving the real program for graphFlows.
	reach := l.newAccessorReach(l.result)
	for _, read := range l.weakHeapReads {
		if l.firstLinkSkips(read.node) {
			continue
		}
		function := &l.result.Functions[read.function]
		receiver := ir.Read{Local: function.Parameters[0], Of: ir.Object}
		access := read.node.AsPropertyAccessExpression()
		name := read.node.Name().Text()
		receiverNode := ast.SkipParentheses(access.Expression)
		view := l.checker.GetTypeAtLocation(receiverNode)
		if ast.IsIdentifier(receiverNode) || receiverNode.Kind == ast.KindPropertyAccessExpression {
			if symbol := l.valueSymbol(receiverNode); symbol != nil {
				view = l.checker.GetTypeOfSymbol(symbol)
			}
		}
		view = l.concrete(l.checker.GetNonNullableType(view))
		isKind := func(kind int) ir.Expression {
			return ir.Binary{
				Operator: ir.Equal,
				Left:     ir.Read{Local: read.kind, Of: ir.Number},
				Right:    ir.NumberConstant{Value: float64(kind)},
			}
		}
		reaches := reach.graph.ReachingAllocations(receiver)
		classes := map[int]bool{}
		for _, site := range reaches.Sites {
			classes[reach.graph.projectionIndex().records[site].Class] = true
		}
		var instances, branches []ir.Statement
		for index, class := range l.result.Classes {
			id := index + 1
			// An incompatible layout can only reach this typed receiver through
			// a hatch. Let it reach the original class-instance storage stop.
			holder := l.classHolders[id]
			if class.Static ||
				(!reaches.Unknown && !classes[id]) ||
				holder == nil ||
				!l.checker.IsTypeAssignableTo(l.relatedShape(holder), view) {
				continue
			}
			body, weakInstanceReadError := l.weakInstanceRead(read.node, receiver, name, id, function.Returns)
			if weakInstanceReadError != nil {
				return weakInstanceReadError
			}
			instances = append(
				instances,
				ir.If{Condition: ir.InstanceOf{Value: receiver, Class: id, Exact: true}, Then: body},
			)
		}
		if len(instances) != 0 {
			branches = append(branches, ir.If{Condition: isKind(ir.UnknownInstance), Then: instances})
		}
		if reaches.Unknown {
			// Errors are not tracked literal allocations. The named Error view
			// proof also accounts for host exceptions and rejections.
			mayError := slices.Contains(reaches.Reasons, "untracked source ir.MakeError") ||
				l.errorMayHide(access.Expression)
			if mayError {
				value := ir.Expression(ir.Undefined{})
				switch name {
				case "stack":
					return l.weakErrorStack(read.node)
				case "name", "message":
					// These slots contain the effective value, including the
					// default in the private absent-message shape.
					value = ir.Property{
						Object:           receiver,
						Name:             name,
						Of:               ir.String,
						NotRecord:        true,
						ResolvedWeakHeap: true,
					}
				default:
					if (name == "code" || name == "filename") || slices.Contains(ir.ErrorOwnKeyStopNames, name) {
						return l.notYet(
							read.node,
							"a weak field read of "+name+" on an Error without a shared property representation",
						)
					}
				}
				result, weakHeapReturnError := l.weakHeapReturn(read.node, name, value, function.Returns, false)
				if weakHeapReturnError != nil {
					return weakHeapReturnError
				}
				branches = append(branches, ir.If{Condition: isKind(ir.UnknownError), Then: []ir.Statement{result}})
			}
		}
		// The branches test the receiver's kind, so they go right after the statement that declares it, found by its
		// local, never by position: a statement weakFieldRead later puts first must not put them ahead of the kind
		// (Emit's should on #gshbgts).
		insert := func(storage []ir.Statement) ([]ir.Statement, error) {
			for index, statement := range storage {
				if declare, isDeclare := statement.(ir.Declare); isDeclare && declare.Local == read.kind {
					return append(
						append(append([]ir.Statement(nil), storage[:index+1]...), branches...),
						storage[index+1:]...,
					), nil
				}
			}
			return nil, fmt.Errorf(
				"compiler bug: a weak_field_read helper at %s has no declaration of its storage kind",
				l.program.Where(read.node),
			)
		}
		if read.optional {
			guard, isGuard := function.Body[0].(ir.If)
			if !isGuard {
				return fmt.Errorf(
					"compiler bug: an optional weak_field_read helper at %s doesn't open with its receiver guard",
					l.program.Where(read.node),
				)
			}
			body, insertError := insert(guard.Then)
			if insertError != nil {
				return insertError
			}
			guard.Then = body
			function.Body[0] = guard
		} else {
			body, insertError := insert(function.Body)
			if insertError != nil {
				return insertError
			}
			function.Body = body
		}
	}
	return nil
}

func (l *lowering) weakInstanceRead(
	node *ast.Node,
	object ir.Expression,
	name string,
	id int,
	to ir.Type,
) ([]ir.Statement, error) {
	var body []ir.Statement
	class := l.result.Classes[id-1]
	for _, field := range class.Fields {
		if field.Private || field.Name != name {
			continue
		}
		value := ir.Property{
			Object:           object,
			Name:             name,
			Of:               field.Value.Type(),
			Class:            id,
			NotRecord:        true,
			ResolvedWeakHeap: true,
			Readiness:        sourceExpression(node),
		}
		var declared *checker.Type
		if holder := l.classHolders[id]; holder != nil {
			if property := l.checker.GetPropertyOfType(holder, name); property != nil {
				declared = l.checker.GetTypeOfSymbol(property)
			}
		}
		result, weakHeapReturnError := l.weakHeapReturn(node, name, value, to, l.weakBoxLosesNull(value, to, declared))
		if weakHeapReturnError != nil {
			return nil, weakHeapReturnError
		}
		if !field.Absent {
			return []ir.Statement{result}, nil
		}
		own := ir.ObjectCall{
			Method:    "hasOwn",
			Arguments: []ir.Expression{object, ir.StringConstant{Index: l.constant(name)}},
			Returns:   ir.Boolean,
		}
		body = append(body, ir.If{Condition: own, Then: []ir.Statement{result}})
		break
	}
	value := ir.Expression(ir.Undefined{})
	var declared *checker.Type
prototype:
	for at := id; at != 0; {
		class := l.result.Classes[at-1]
		for _, descriptor := range class.Accessors {
			if descriptor.Name != name {
				continue
			}
			if getter := descriptor.Getter; getter >= 0 {
				call := ir.Call{
					Function:  getter,
					Arguments: []ir.Expression{object},
					Returns:   l.result.Functions[getter].Returns,
				}
				if class.Literal {
					// A literal's descriptor supplies the captured environment.
					// Exact identity above still proves a single call target.
					call.Accessor = name
				}
				value = call
				if getterNode := l.getterDeclarations[getter]; getterNode != nil {
					declared = l.checker.GetTypeAtLocation(getterNode.Name())
				}
			}
			break prototype
		}
		for _, method := range class.Methods {
			if method >= 0 && l.result.Functions[method].MethodName == name &&
				(class.Base == 0 || !slices.Contains(l.result.Classes[class.Base-1].Methods, method)) {
				return nil, l.weakPrototypeMethod(node, name)
			}
		}
		at = class.Base
	}
	result, weakHeapReturnError := l.weakHeapReturn(node, name, value, to, l.weakBoxLosesNull(value, to, declared))
	if weakHeapReturnError != nil {
		return nil, weakHeapReturnError
	}
	return append(body, result), nil
}

// Boxing a bare pointer cannot recover null when it shares the undefined word.
func (l *lowering) weakBoxLosesNull(value ir.Expression, to ir.Type, declared *checker.Type) bool {
	from := value.Type()
	return to == ir.Union && from != ir.Union && from.IsReference() && (declared == nil || l.includesNull(declared))
}

func (l *lowering) weakHeapReturn(
	node *ast.Node,
	name string,
	value ir.Expression,
	to ir.Type,
	losesNull bool,
) (ir.Return, error) {
	from := value.Type()
	switch {
	case from != 0 && from == to:
		return ir.Return{Value: value}, nil
	case to.IsMaybe() && from == to.Present():
		return ir.Return{Value: fit(value, to)}, nil
	}
	if _, absent := value.(ir.Undefined); absent && (to.IsMaybe() || to.IsReference()) {
		return ir.Return{Value: fit(value, to)}, nil
	}
	if to == ir.Union && !losesNull && slices.Contains(dynamicKeyedGetterReturns, from) {
		return ir.Return{Value: fit(value, to)}, nil
	}
	return ir.Return{}, l.notYet(
		node,
		"a weak field read of "+name+" with no value-preserving conversion from "+typeName(from)+" to "+typeName(to),
	)
}
