package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/internal/flow"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
	"reflect"
	"slices"
)

func sourceExpression(node *ast.Node) string {
	file := ast.GetSourceFileOfNode(node)
	return file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
}

// Literal placeholder initializers reserve the existing uninitialized slot.
// An outer type annotation, as in scanner.ts Script_Extensions, carries no value.
func (lowering *lowering) uninitializedInitializer(node *ast.Node) bool {
	if node == nil {
		return false
	}
	node = ast.SkipParentheses(node)
	for node.Kind == ast.KindAsExpression {
		node = ast.SkipParentheses(node.AsAsExpression().Expression)
	}
	if node.Kind != ast.KindNonNullExpression {
		return false
	}
	operand := ast.SkipParentheses(node.AsNonNullExpression().Expression)
	if operand.Kind == ast.KindNullKeyword {
		return true
	}
	if operand.Kind != ast.KindIdentifier || operand.Text() != "undefined" {
		return false
	}
	symbol := lowering.symbol(operand)
	if symbol == nil || len(symbol.Declarations) == 0 {
		return true
	}
	return load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0]))
}

func (lowering *lowering) uninitializedDeclaration(node *ast.Node) bool {
	switch node.Kind {
	case ast.KindVariableDeclaration:
		return node.AsVariableDeclaration().ExclamationToken != nil ||
			lowering.uninitializedInitializer(node.AsVariableDeclaration().Initializer)
	case ast.KindPropertyDeclaration:
		return node.PostfixToken() != nil && node.PostfixToken().Kind == ast.KindExclamationToken ||
			lowering.uninitializedInitializer(node.AsPropertyDeclaration().Initializer)
	}
	return false
}

// readiness uses the existing CFG, including its exceptional edges. Ordinary
// assignments make slots ready; placeholder assignments reset their readiness.
// Captures and globals participate in this bit analysis even though value SSA excludes them.
func readiness(program *ir.Program) {
	// A record's named fields live in a counted table, not inline slots.
	// Retain their representation checks even through a narrower parameter view.
	if program.CheckedFields == nil {
		program.CheckedFields = map[string]bool{}
	}
	markRecord := func(node any) bool {
		if literal, ok := node.(ir.ObjectLiteral); ok && literal.Record {
			for _, field := range literal.Fields {
				program.CheckedFields[field.Name] = true
			}
		}
		if set, ok := node.(ir.SetProperty); ok && set.Record {
			program.CheckedFields[set.Name] = true
		}
		return true
	}
	walk(program.Main, markRecord)
	for _, function := range program.Functions {
		walk(function.Body, markRecord)
	}
	names := map[string]bool{}
	resettable := map[int]bool{}
	walk(program.Main, func(node any) bool {
		if assign, ok := node.(ir.Assign); ok && assign.Uninitialized {
			resettable[assign.Local] = true
		}
		if value, ok := node.(ir.ObjectLiteral); ok {
			for _, field := range value.Fields {
				if field.Uninitialized {
					names[field.Name] = true
				}
			}
		}
		if value, ok := node.(ir.SetProperty); ok && value.Uninitialized {
			names[value.Name] = true
		}
		return true
	})
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			if assign, ok := node.(ir.Assign); ok && assign.Uninitialized {
				resettable[assign.Local] = true
			}
			if value, ok := node.(ir.ObjectLiteral); ok {
				for _, field := range value.Fields {
					if field.Uninitialized {
						names[field.Name] = true
					}
				}
			}
			if value, ok := node.(ir.SetProperty); ok && value.Uninitialized {
				names[value.Name] = true
			}
			return true
		})
	}
	program.UninitializedFields = names
	marked := len(names) != 0
	for _, local := range program.Locals {
		marked = marked || local.Uninitialized
	}
	if !marked {
		clear := func(body []ir.Statement) []ir.Statement {
			for index, statement := range body {
				body[index] = readinessStatement(statement, program, names, nil, nil)
			}
			return body
		}
		program.Main = clear(program.Main)
		for index := range program.Functions {
			program.Functions[index].Body = clear(program.Functions[index].Body)
		}
		return
	}
	for function := -1; function < len(program.Functions); function++ {
		// The graph's locations still point into the original body, while the local metadata
		// copy lets its existing builder track cells and globals without changing value SSA.
		tracked := *program
		tracked.Locals = slices.Clone(program.Locals)
		for index := range tracked.Locals {
			tracked.Locals[index].Global, tracked.Locals[index].Captured = false, false
		}
		graph := flow.Build(&tracked, function)
		fieldSlots := map[fieldReadiness]int{}
		statements := program.Main
		if function >= 0 {
			statements = program.Functions[function].Body
		}
		walk(statements, func(node any) bool {
			if property, ok := node.(ir.Property); ok && names[property.Name] {
				if local, ok := readinessObject(property.Object); ok {
					key := fieldReadiness{local, property.Name}
					if _, found := fieldSlots[key]; !found {
						fieldSlots[key] = len(program.Locals) + len(fieldSlots)
					}
				}
			}
			return true
		})
		count := len(program.Locals) + len(fieldSlots)
		ins, outs, exceptional := map[flow.BlockId][]bool{}, map[flow.BlockId][]bool{}, map[flow.BlockId][]bool{}
		for _, block := range graph.Blocks {
			ins[block.Id], outs[block.Id], exceptional[block.Id] = make(
				[]bool,
				count,
			), make([]bool, count), make([]bool, count)
			// Must analysis starts at top away from entry; loops converge by intersection.
			if block.Id != graph.Entry {
				for index := 0; index < count; index++ {
					ins[block.Id][index], outs[block.Id][index], exceptional[block.Id][index] = true, true, true
				}
			}
		}
		entry := make([]bool, count)
		for index, local := range program.Locals {
			entry[index] = !local.Uninitialized && local.Placeholder == ""
		}
		changed := true
		for changed {
			changed = false
			for _, block := range graph.Blocks {
				state := slices.Clone(entry)
				if block.Id != graph.Entry {
					for index := range state {
						state[index] = true
					}
					for _, pred := range block.Predecessors {
						previous := outs[pred]
						parent, _ := graph.Block(pred)
						if edge, ok := parent.Terminal.(*flow.MayThrow); ok && edge.Handler == block.Id {
							previous = exceptional[pred]
						}
						for index := range state {
							state[index] = state[index] && previous[index]
						}
					}
				}
				if !slices.Equal(ins[block.Id], state) {
					ins[block.Id] = slices.Clone(state)
					changed = true
				}
				beforeLast := slices.Clone(state)
				for _, id := range block.Instructions {
					instruction := graph.Instructions[id]
					if readinessCalls(instruction) {
						// A called closure can reset a captured or global placeholder.
						for index, local := range program.Locals {
							if resettable[index] && (local.Captured || local.Global) {
								state[index] = false
							}
						}
						for _, slot := range fieldSlots {
							state[slot] = false
						}
					}
					beforeLast = slices.Clone(state)
					readinessWrite(program, graph, instruction, state, fieldSlots)
				}
				if !slices.Equal(outs[block.Id], state) {
					outs[block.Id] = state
					changed = true
				}
				if !slices.Equal(exceptional[block.Id], beforeLast) {
					exceptional[block.Id] = beforeLast
					changed = true
				}
			}
		}
		for _, block := range graph.Blocks {
			state := slices.Clone(ins[block.Id])
			for _, id := range block.Instructions {
				instruction := graph.Instructions[id]
				if readinessCalls(instruction) {
					// A called closure can reset a captured or global placeholder.
					for index, local := range program.Locals {
						if resettable[index] && (local.Captured || local.Global) {
							state[index] = false
						}
					}
					for _, slot := range fieldSlots {
						state[slot] = false
					}
				}
				if instruction.Part == 0 {
					*instruction.At = readinessStatement(*instruction.At, program, names, state, fieldSlots)
				}
				readinessWrite(program, graph, instruction, state, fieldSlots)
			}
		}
	}
}

func readinessWrite(
	program *ir.Program,
	graph *flow.Function,
	instruction *flow.Instruction,
	state []bool,
	fields map[fieldReadiness]int,
) {
	for _, place := range instruction.Defines {
		local := int(graph.Identifiers[place.Identifier].Declaration) - 1
		ready := true
		if declare, ok := (*instruction.At).(ir.Declare); ok {
			ready = !declare.Uninitialized
		}
		if assign, ok := (*instruction.At).(ir.Assign); ok {
			ready = !assign.Uninitialized
		}
		if ready && program.Locals[local].Placeholder != "" {
			switch statement := (*instruction.At).(type) {
			case ir.Declare:
				ready = placeholderProven(statement.Value, program, state, fields)
			case ir.Assign:
				ready = placeholderProven(statement.Value, program, state, fields)
			}
		}
		state[local] = ready
		for field, slot := range fields {
			if field.local == local {
				state[slot] = false
			}
		}
	}
	if set, ok := (*instruction.At).(ir.SetProperty); ok {
		assignedReady := !set.Uninitialized && placeholderProven(set.Value, program, state, fields)
		// Another binding may alias this receiver. Invalidate every matching field
		// before restoring only the receiver whose write this instruction proves.
		for field, slot := range fields {
			if field.name == set.Name {
				state[slot] = false
			}
		}
		if local, ok := readinessObject(set.Object); ok {
			if slot, found := fields[fieldReadiness{local, set.Name}]; found {
				state[slot] = assignedReady
			}
		}
	}
}

// Transform just this instruction's expressions. Nested statements have their own graph locations.
func readinessStatement(
	statement ir.Statement,
	program *ir.Program,
	fields map[string]bool,
	ready []bool,
	fieldSlots map[fieldReadiness]int,
) ir.Statement {
	var transform func(reflect.Value) reflect.Value
	transform = func(value reflect.Value) reflect.Value {
		if value.Kind() == reflect.Interface {
			if value.IsNil() || ready != nil && value.Type() == statementType {
				return value
			}
			mapped := transform(value.Elem())
			node := mapped.Interface()
			switch expression := node.(type) {
			case ir.PlaceholderUse:
				node = placeholderUseValue(expression, program, ready, fieldSlots)
			case ir.Read:
				if expression.Unset {
					expression.Readiness = ""
					expression.Checked = expression.Checked && program.Locals[expression.Local].Ready != 0
				} else if program.Locals[expression.Local].Uninitialized && !ready[expression.Local] {
					if expression.Readiness == "" {
						expression.Readiness = program.Locals[expression.Local].Name
					}
					if origin := program.Locals[expression.Local].InitializerExpression; origin != "" {
						expression.Readiness = origin
					}
					expression.Checked = false
				} else {
					expression.Readiness = ""
					if program.Locals[expression.Local].Uninitialized {
						expression.Checked = false
					}
				}
				node = expression
			case ir.ObjectLiteral:
				if expression.Spread != nil && len(fields) > 0 {
					expression.NoReuse = true
					if expression.SpreadReadiness == "" {
						expression.SpreadReadiness = "object spread"
					}
				} else {
					expression.SpreadReadiness = ""
				}
				node = expression
			case ir.Property:
				if !expression.Unset && (!program.CheckedRead(expression) || expression.Method &&
					!certifiedUntaggedCallableRead(program, program.ViewContractTypes[expression.ViewTypeID])) {
					expression.View = ""
					expression.ViewType = ""
					expression.ViewAllowed = nil
					expression.ViewContract = 0
				} else {
					expression.ViewContract = emittedViewContract(program, expression)
				}
				proven := false
				if local, ok := readinessObject(expression.Object); ok {
					if slot, found := fieldSlots[fieldReadiness{local, expression.Name}]; found {
						proven = ready[slot]
					}
				}
				if expression.Unset {
					expression.Readiness = ""
				} else if fields[expression.Name] && !proven {
					if expression.Readiness == "" {
						expression.Readiness = expression.Name
					}
				} else {
					expression.Readiness = ""
				}
				node = expression
			}
			result := reflect.New(value.Type()).Elem()
			result.Set(reflect.ValueOf(node))
			return result
		}
		switch value.Kind() {
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(transform(value.Field(index)))
			}
			return result
		case reflect.Array:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(transform(value.Index(index)))
			}
			return result
		case reflect.Slice:
			if value.IsNil() || ready != nil && value.Type() == reflect.TypeOf([]ir.Statement{}) {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(transform(value.Index(index)))
			}
			return result
		}
		return value
	}
	result := transform(reflect.ValueOf(statement)).Interface().(ir.Statement)
	if assign, ok := result.(ir.Assign); ok && program.Locals[assign.Local].Uninitialized {
		assign.Checked = false
		result = assign
	}
	return result
}

// A field fact belongs to one binding's current object, never just to its field name.
type fieldReadiness struct {
	local int
	name  string
}

func readinessObject(value ir.Expression) (int, bool) {
	switch value := value.(type) {
	case ir.Read:
		return value.Local, true
	case ir.Defined:
		return readinessObject(value.Value)
	case ir.Narrow:
		return readinessObject(value.Value)
	}
	return 0, false
}
func readinessCalls(instruction *flow.Instruction) bool {
	var node any = instruction.Expression
	if node == nil {
		switch statement := (*instruction.At).(type) {
		case ir.SetProperty, ir.SetIndex:
			node = statement
		}
	}
	// A yield hands control to the consumer, which runs before the body goes on, as a call would.
	if evaluate, ok := (*instruction.At).(ir.Evaluate); ok {
		if _, yields := evaluate.Value.(ir.Yield); yields {
			return true
		}
	}
	calls := false
	walk(node, func(node any) bool {
		switch node.(type) {
		case ir.Call, ir.CallClosure, ir.ArrayMap, ir.ArrayVisit, ir.ArrayReduce, ir.ArraySort, ir.ArrayFrom, ir.MapForEach, ir.GeneratorNext, ir.IteratorNext:
			calls = true
		}
		return true
	})
	return calls
}

// assertionInitializer recognizes syntax only; its operand is evaluated at the declaration.
func assertionInitializer(node *ast.Node) bool {
	return node != nil && ast.SkipParentheses(node).Kind == ast.KindNonNullExpression
}

// TypeScript assertions are eager checks, including in storage initializers.
func (lowering *lowering) lazyAssertionInitializer(node *ast.Node) bool {
	return assertionInitializer(node) && !lowering.checkedAssertionSource(node)
}

func assertionVarList(list *ast.Node) bool {
	for _, declaration := range list.AsVariableDeclarationList().Declarations.Nodes {
		if !ast.IsIdentifier(declaration.Name()) ||
			!assertionInitializer(declaration.AsVariableDeclaration().Initializer) {
			return false
		}
	}
	return len(list.AsVariableDeclarationList().Declarations.Nodes) > 0
}

// lazyAssertion holds the original representation once and assigns only when present.
func (lowering *lowering) lazyAssertion(
	node *ast.Node,
	to ir.Type,
) ([]ir.Statement, ir.Expression, ir.Expression, error) {
	operand := ast.SkipParentheses(node).AsNonNullExpression().Expression
	value, expressionError := lowering.expression(operand)
	if expressionError != nil {
		return nil, nil, nil, expressionError
	}
	for {
		switch narrowed := value.(type) {
		case ir.Unwrap:
			value = narrowed.Value
		case ir.Defined:
			value = narrowed.Value
		case ir.Narrow:
			value = narrowed.Value
		default:
			goto stored
		}
	}
stored:
	if weak, ok := value.(ir.WeakTarget); ok {
		weak.Present = false
		value = weak
	}
	if !value.Type().IsMaybe() && !value.Type().IsReference() {
		return nil, ir.BooleanConstant{Value: true}, fit(value, to), nil
	}
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "assertion_initializer", Type: value.Type(), Function: lowering.functionIndex},
	)
	read := ir.Read{Local: local, Of: value.Type()}
	present := ir.Expression(ir.BooleanConstant{Value: true})
	if value.Type().IsMaybe() {
		present = ir.Unary{Operator: ir.Not, Operand: ir.IsUndefined{Value: read}}
	} else if value.Type().IsReference() {
		present = ir.Unary{
			Operator: ir.Not,
			Operand:  ir.Binary{Operator: ir.Or, Left: ir.IsUndefined{Value: read}, Right: ir.IsNull{Value: read}},
		}
	}
	assigned := fit(read, to)
	if read.Type() == ir.Union && to != ir.Union {
		assigned = ir.Narrow{Value: read, To: to}
	}
	return []ir.Statement{ir.Declare{Local: local, Value: value}}, present, assigned, nil
}

// emittedViewContract is the contract a checked read hands emission: its declared type's, once lowering knows the
// type, otherwise the one the read was built with. Readiness writes it and unemittableCheckedViewRead reads it, so a
// read is judged by the contract emission will see, whichever of them runs first.
func emittedViewContract(program *ir.Program, read ir.Property) ir.ViewContractID {
	if read.ViewTypeID != 0 {
		return program.ViewContractTypes[read.ViewTypeID]
	}
	return read.ViewContract
}
