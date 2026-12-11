package lower

import (
	"sort"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// newClassValue dispatches through a kept class constructor, rather than assuming
// that its result type identifies the runtime allocator. A function constructor an
// allocator getter hands out is dispatched to as its synthesized class
// (function_constructor.go); any other function-based constructor retains its
// existing unsupported receiver semantics.
func (lowering *lowering) newClassValue(node *ast.Node) (ir.Expression, bool, error) {
	created := node.AsNewExpression()
	target := lowering.concrete(lowering.checker.GetTypeAtLocation(created.Expression))
	if len(lowering.checker.GetSignaturesOfType(target, checker.SignatureKindConstruct)) != 1 {
		return nil, false, nil
	}
	declarations := []*ast.Node{}
	for _, declaration := range lowering.classes {
		if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAbstract|ast.ModifierFlagsAmbient) {
			continue
		}
		if !lowering.needsStatics(declaration) {
			// Such classes currently have no first-class constructor value.
			continue
		}
		if lowering.checker.IsTypeAssignableTo(
			lowering.checker.GetTypeOfSymbol(lowering.symbol(declaration.Name())),
			target,
		) {
			if len(declaration.TypeParameters()) != 0 {
				return nil, true, lowering.notYet(node, "a generic class constructor value")
			}
			declarations = append(declarations, declaration)
		}
	}
	// A function constructor an allocator getter's cast hands out is a candidate too (#837zjkt,
	// function_constructor.go): built here, since function bodies lower before the module statement that holds
	// the cast, and judged by reach once lowering is done.
	synthesized, functionConstructorCandidatesError := lowering.functionConstructorCandidates(node, target)
	if functionConstructorCandidatesError != nil {
		return nil, true, functionConstructorCandidatesError
	}
	if len(declarations) == 0 && len(synthesized) == 0 {
		return nil, false, nil
	}
	if len(declarations) != 0 && len(synthesized) != 0 {
		return nil, true, lowering.notYet(node, "a constructor value that may be a class or a function constructor")
	}
	if len(synthesized) != 0 && strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
		return nil, true, &Refused{
			Where: lowering.program.Where(node),
			What:  "a new through a function constructor's allocator in .a",
			Fix:   "move the file to .ts, where the new's object is born as a checked view",
		}
	}
	sort.Slice(declarations, func(left, right int) bool {
		return lowering.program.Where(declarations[left]) < lowering.program.Where(declarations[right])
	})
	type candidate struct{ identity, constructor int }
	candidates := []candidate{}
	for _, declaration := range declarations {
		signatures := lowering.checker.GetSignaturesOfType(
			lowering.checker.GetTypeOfSymbol(lowering.symbol(declaration.Name())),
			checker.SignatureKindConstruct,
		)
		if len(signatures) != 1 {
			return nil, true, lowering.notYet(node, "an overloaded class constructor value")
		}
		instance, instantiateError := lowering.instantiate(
			declaration,
			lowering.checker.GetReturnTypeOfSignature(signatures[0]),
			node,
		)
		if instantiateError != nil {
			return nil, true, instantiateError
		}
		static, staticInstanceError := lowering.staticInstance(declaration)
		if staticInstanceError != nil {
			return nil, true, staticInstanceError
		}
		candidates = append(candidates, candidate{identity: static.class, constructor: instance.constructor})
	}
	for _, built := range synthesized {
		candidates = append(candidates, candidate{identity: built.static, constructor: built.constructor})
	}
	constructor, classConstructorValueError := lowering.classConstructorValue(created.Expression)
	if classConstructorValueError != nil {
		return nil, true, classConstructorValueError
	}
	if constructor.Type() != ir.Object {
		return nil, true, lowering.notYet(node, "a constructor value without class storage")
	}
	arguments := []ir.Expression{constructor}
	for _, argument := range nodesOf(created.Arguments) {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, lowering.notYet(argument, "a spread into a constructor value")
		}
		value, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		arguments = append(arguments, value)
	}
	builder := lowering.libraryArrayBuilder(arguments)
	receiver := builder.read(builder.parameters[0])
	for _, candidate := range candidates {
		function := lowering.result.Functions[candidate.constructor]
		if len(function.Parameters) != len(arguments)-1 {
			return nil, true, lowering.notYet(node, "a constructor value with omitted or rest arguments")
		}
		forwarded := []ir.Expression{}
		for index, parameter := range function.Parameters {
			value := fit(builder.read(builder.parameters[index+1]), lowering.result.Locals[parameter].Type)
			if value.Type() != lowering.result.Locals[parameter].Type {
				return nil, true, lowering.notYet(
					node,
					"a constructor value argument with a different native representation",
				)
			}
			forwarded = append(forwarded, value)
		}
		builder.body = append(builder.body, ir.If{
			Condition: ir.InstanceOf{Value: receiver, Class: candidate.identity, Exact: true},
			Then: []ir.Statement{
				ir.Return{Value: ir.Call{Function: candidate.constructor, Arguments: forwarded, Returns: ir.Object}},
			},
		})
	}
	// Never silently substitute a statically guessed allocator for an unknown value.
	builder.body = append(builder.body, ir.Panic{
		Message: ir.StringConstant{
			Index: lowering.constant("a constructor value without a registered class allocator"),
		},
	})
	dispatch := builder.function
	made := builder.finish("class_value_new", ir.Undefined{Of: ir.Object})
	if len(synthesized) == 0 {
		return made, true, nil
	}
	// The road is judged once lowering is done (checkFunctionConstructorRoads), and the object is born as a
	// checked view of the construct signature's result, so every read through it is checked. It's given no
	// source type: a function constructor's declared this can claim a field its body never writes, so no
	// type here names the layout, and a source that claimed one would let a read through a wider type skip
	// its check (lowering_view_widened.go).
	record := functionConstructorNew{node: node, dispatch: dispatch}
	for _, built := range synthesized {
		record.candidates = append(record.candidates, built.index)
	}
	lowering.functionConstructorNews = append(lowering.functionConstructorNews, record)
	viewed, viewError := lowering.view(node, made, nil, lowering.concrete(
		lowering.checker.GetReturnTypeOfSignature(
			lowering.checker.GetSignaturesOfType(target, checker.SignatureKindConstruct)[0],
		),
	))
	if viewError != nil {
		return nil, true, viewError
	}
	return viewed, true, nil
}

// Keep constructor-cache assignment inside the branch that initializes it. The
// existing general assignment lowering supplies checks and ownership. Global
// bindings use a direct helper; closed lexical initializers capture one cache cell.
func (lowering *lowering) classConstructorValue(node *ast.Node) (ir.Expression, error) {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind != ast.KindBinaryExpression {
		return lowering.expression(unwrapped)
	}
	binary := unwrapped.AsBinaryExpression()
	switch binary.OperatorToken.Kind {
	case ast.KindQuestionQuestionToken, ast.KindBarBarToken:
		left, classConstructorValueError := lowering.classConstructorValue(binary.Left)
		if classConstructorValueError != nil {
			return nil, classConstructorValueError
		}
		right, classConstructorValueError := lowering.classConstructorValue(binary.Right)
		if classConstructorValueError != nil {
			return nil, classConstructorValueError
		}
		if left.Type() != ir.Object || right.Type() != ir.Object {
			return nil, lowering.notYet(unwrapped, "a constructor cache without class storage")
		}
		// A constructor object is truthy; its only falsy stored values are nullish.
		return ir.Coalesce{Value: left, Fallback: right, Of: ir.Object}, nil
	case ast.KindEqualsToken:
		target := ast.SkipParentheses(binary.Left)
		if !ast.IsIdentifier(target) {
			return nil, lowering.notYet(unwrapped, "a constructor-cache assignment without a known identifier binding")
		}
		local, known := lowering.local(target)
		if !known {
			return nil, lowering.notYet(unwrapped, "a constructor-cache assignment without a known identifier binding")
		}
		statements, assignmentError := lowering.assignment(unwrapped)
		if assignmentError != nil {
			return nil, assignmentError
		}
		if lowering.result.Locals[local].Type != ir.Object {
			return nil, lowering.notYet(unwrapped, "a constructor cache without class storage")
		}
		builder := lowering.libraryArrayBuilder(nil)
		builder.body = statements
		if !lowering.result.Locals[local].Global {
			// This helper captures exactly the cache cell. Require a closed initializer,
			// so no other caller local can be read from the generated closure.
			if len(statements) != 1 {
				return nil, lowering.notYet(
					unwrapped,
					"a lexical constructor-cache initializer with additional statements",
				)
			}
			assignment, plain := statements[0].(ir.Assign)
			if !plain || assignment.Local != local {
				return nil, lowering.notYet(
					unwrapped,
					"a lexical constructor-cache initializer without a plain assignment",
				)
			}
			closed := false
			switch value := assignment.Value.(type) {
			case ir.Read:
				closed = lowering.result.Locals[value.Local].Global
			case ir.Call:
				targets := lowering.result.CallTargets(value)
				closed = len(value.Arguments) == 0 && len(targets) > 0
				for _, target := range targets {
					initializer := lowering.result.Functions[target]
					closed = closed && !initializer.Closure && len(initializer.Environment) == 0
				}
			case ir.CallClosure:
				// The call reads only a global, and the getter carries its own environment.
				receiver, _, ok := propertyClosureCall(value)
				closed = ok && lowering.result.Locals[receiver].Global
			default:
				// Every other initializer may need captures, so closed stays false and it's refused below.
			}
			if !closed {
				return nil, lowering.notYet(
					unwrapped,
					"a lexical constructor-cache initializer needing additional captures",
				)
			}
			lowering.result.Locals[local].Captured = true
			builder.finish("class_constructor_cache", builder.read(local))
			function := &lowering.result.Functions[builder.function]
			function.Closure = true
			function.Environment = []int{local}
			return ir.CallClosure{Closure: ir.MakeClosure{Function: builder.function}, Returns: ir.Object}, nil
		}
		return builder.finish("class_constructor_cache", builder.read(local)), nil
	default:
		return lowering.expression(unwrapped)
	}
}
