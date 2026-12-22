package lower

import (
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
	"reflect"
	"slices"
)

func sourceExpression(node *ast.Node) string {
	file := ast.GetSourceFileOfNode(node)
	return file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
}

// readiness uses the existing CFG, including its exceptional edges. Ordinary
// assignments make slots ready; placeholder assignments reset their readiness.
// Captures and globals participate in this bit analysis even though the values' static single assignment form
// excludes them.
// Mutates: program is the lowered program this pass marks in place: its checked and uninitialized fields, and
// each statement's reads with whether what they read is ready.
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
		// copy lets its existing builder track cells and globals without changing the values' static single
		// assignment form.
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
					for _, predecessor := range block.Predecessors {
						previous := outs[predecessor]
						parent, _ := graph.Block(predecessor)
						if edge, ok := parent.Terminal.(*flow.MayThrow); ok && edge.Handler == block.Id {
							previous = exceptional[predecessor]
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
					readinessNestedWrites(program, instruction, state, fieldSlots)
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
				readinessNestedWrites(program, instruction, state, fieldSlots)
				if instruction.Part == 0 {
					*instruction.At = readinessStatement(*instruction.At, program, names, state, fieldSlots)
				}
				readinessWrite(program, graph, instruction, state, fieldSlots)
			}
		}
	}
}

// readinessWrite updates state for what instruction defines: each local it declares or assigns, and each field
// of a receiver it writes.
// Mutates: state is the analysis's readiness at this point in the block, which each instruction's writes move on.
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
			default:
				// Only a declaration's or an assignment's value is a placeholder to prove; any other definition
				// stays ready.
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

// readinessNestedWrites clears what the statements inside an instruction's own expressions may leave unset: the
// write in (n.parent = undefined!, 0), or the one x ||= y holds. The graph gives those statements no instruction, so
// each write among them counts before the whole instruction, wherever it runs in it, and can only take readiness
// away: the write may be behind a condition, so a set slot is never learned from one, and a read after it keeps its
// check. It goes round until nothing more is cleared, since one write's value may read a slot another clears.
//
// Mutates: state is the analysis's readiness at this point in the block, whose slots these writes clear.
func readinessNestedWrites(
	program *ir.Program,
	instruction *flow.Instruction,
	state []bool,
	fields map[fieldReadiness]int,
) {
	writes := nestedStatementWrites(*instruction.At)
	for cleared := len(writes) > 0; cleared; {
		cleared = false
		clearSlot := func(slot int) {
			cleared = cleared || state[slot]
			state[slot] = false
		}
		for _, write := range writes {
			switch write := write.(type) {
			case ir.Assign:
				if write.Uninitialized || program.Locals[write.Local].Placeholder != "" &&
					!placeholderProven(write.Value, program, state, fields) {
					clearSlot(write.Local)
				}
				for field, slot := range fields {
					if field.local == write.Local {
						clearSlot(slot)
					}
				}
			case ir.SetProperty:
				if write.Uninitialized || !placeholderProven(write.Value, program, state, fields) {
					for field, slot := range fields {
						if field.name == write.Name {
							clearSlot(slot)
						}
					}
				}
			}
		}
	}
}

// nestedStatementWrites is each assignment and property write inside statement's own expressions. A write in a body
// the graph lays out itself, a branch's or a loop's, isn't one: it has an instruction of its own.
func nestedStatementWrites(statement ir.Statement) []ir.Statement {
	writes := []ir.Statement{}
	var visit func(value reflect.Value)
	visit = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() || value.Type() == statementType {
				return
			}
			walkValue(value.Elem(), func(node any) bool {
				switch write := node.(type) {
				case ir.Assign:
					writes = append(writes, write)
				case ir.SetProperty:
					writes = append(writes, write)
				}
				return true
			})
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				visit(value.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				visit(value.Index(index))
			}
		}
	}
	visit(reflect.ValueOf(statement))
	return writes
}

// readinessStatement transforms just this instruction's expressions, with every statement inside one of them, which
// has no graph location of its own: state holds for all of it, since readinessNestedWrites cleared what it may unset.
// A statement in a body the graph lays out has its own instruction, so it's left for that.
func readinessStatement(
	statement ir.Statement,
	program *ir.Program,
	fields map[string]bool,
	ready []bool,
	fieldSlots map[fieldReadiness]int,
) ir.Statement {
	inExpression := false
	var transform func(reflect.Value) reflect.Value
	transform = func(value reflect.Value) reflect.Value {
		if value.Kind() == reflect.Interface {
			if value.IsNil() || ready != nil && !inExpression && value.Type() == statementType {
				return value
			}
			outer := inExpression
			inExpression = true
			defer func() { inExpression = outer }()
			mapped := transform(value.Elem())
			node := mapped.Interface()
			switch expression := node.(type) {
			case ir.Assign:
				node = readinessAssignment(expression, program)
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
					!certifiedUntaggedCallableRead(program, program.ViewContractTypes[expression.ViewTypeId])) {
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
			if value.IsNil() || ready != nil && !inExpression && value.Type() == reflect.TypeOf([]ir.Statement{}) {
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
	transformed := transform(reflect.ValueOf(statement)).Interface()
	result, isStatement := transformed.(ir.Statement)
	if !isStatement {
		// Invariant: transform rebuilds a struct as its own type, so a statement comes back a statement.
		panic(fmt.Sprintf("readiness made a %T of a statement", transformed))
	}
	if assign, ok := result.(ir.Assign); ok {
		result = readinessAssignment(assign, program)
	}
	return result
}

// readinessAssignment is assign without a dead-zone check where its local keeps an unset flag of its own, which the
// assignment sets.
func readinessAssignment(assign ir.Assign, program *ir.Program) ir.Assign {
	if program.Locals[assign.Local].Uninitialized {
		assign.Checked = false
	}
	return assign
}

// A field fact belongs to one binding's current object, never just to its field name.
type fieldReadiness struct {
	local int
	name  string
}

func readinessObject(value ir.Expression) (int, bool) {
	switch held := value.(type) {
	case ir.Read:
		return held.Local, true
	case ir.Defined:
		return readinessObject(held.Value)
	case ir.Narrow:
		return readinessObject(held.Value)
	default:
		// Every other expression holds no local object whose fields readiness tracks.
	}
	return 0, false
}
func readinessCalls(instruction *flow.Instruction) bool {
	// A yield hands control to the consumer, which runs before the body goes on, as a call would.
	if evaluate, ok := (*instruction.At).(ir.Evaluate); ok {
		if _, yields := evaluate.Value.(ir.Yield); yields {
			return true
		}
	}
	calls := false
	visit := func(node any) bool {
		switch node.(type) {
		case ir.Call, ir.CallClosure, ir.ArrayMap, ir.ArrayVisit, ir.ArrayReduce, ir.ArraySort, ir.ArrayFrom,
			ir.MapForEach, ir.GeneratorNext, ir.IteratorNext:
			calls = true
		}
		return true
	}
	if instruction.Expression != nil {
		walk(instruction.Expression, visit)
		return calls
	}
	switch statement := (*instruction.At).(type) {
	case ir.SetProperty, ir.SetIndex:
		walk(statement, visit)
	default:
		// Any other statement with no expression of its own evaluates nothing here.
	}
	return calls
}

// assertionInitializer recognizes syntax only; its operand is evaluated at the declaration.
func assertionInitializer(node *ast.Node) bool {
	return node != nil && ast.SkipParentheses(node).Kind == ast.KindNonNullExpression
}

// assertionVarDeclarations says each of list's declarations names one identifier and initializes it with a non-null
// assertion: a var list of these is lowered where any other var list is refused.
func assertionVarDeclarations(list *ast.Node) bool {
	for _, declaration := range list.AsVariableDeclarationList().Declarations.Nodes {
		if !ast.IsIdentifier(declaration.Name()) ||
			!assertionInitializer(declaration.AsVariableDeclaration().Initializer) {
			return false
		}
	}
	return len(list.AsVariableDeclarationList().Declarations.Nodes) > 0
}

// emittedViewContract is the contract a checked read hands emission: its declared type's, once lowering knows the
// type, otherwise the one the read was built with. Readiness writes it and unemittableCheckedViewRead reads it, so a
// read is judged by the contract emission will see, whichever of them runs first.
func emittedViewContract(program *ir.Program, read ir.Property) ir.ViewContractId {
	if read.ViewTypeId != 0 {
		return program.ViewContractTypes[read.ViewTypeId]
	}
	return read.ViewContract
}
