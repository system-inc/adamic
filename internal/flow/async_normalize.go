package flow

import (
	"github.com/system-inc/adamic/internal/ir"
	"reflect"
	"slices"
)

// NormalizeAsync exposes awaits and yields after ordinary lowering. All operands before a suspension
// are snapshots, including mutable reads. Conditional operands remain conditional. A generator's body
// is normalized as an async body is, so every local lives in a frame cell (rule 3: anything live
// across a yield is a frame local, never a C local).
//
// Mutates: program is the lowered program this pass rewrites in place, as every pass after lowering does: its
// module body moves into an async wrapper function, its suspending bodies are replaced, and its generated types
// gain the async ones.
func NormalizeAsync(program *ir.Program) error {
	if containsAwait(reflect.ValueOf(program.Main)) {
		index := len(program.Functions)
		// Catch bindings and other lexical module locals move into the wrapper
		// with its body; they must live in the suspension frame, not C locals.
		for local, declared := range program.Locals {
			if !declared.Global && declared.Function < 0 {
				program.Locals[local].Function = index
			}
		}
		program.Functions = append(program.Functions, ir.Function{
			Name:      "module",
			Async:     true,
			AsyncSite: asyncSourceSite(reflect.ValueOf(program.Main)),
			Returns:   ir.Promise,
			Body:      program.Main,
		})
		program.AsyncEntry = index + 1
		program.Main = nil
		// The top level's own locals (a catch binding, a block's let) belong to the module
		// function now, so they get frame cells and the frame releases them. Globals stay global.
		for local := range program.Locals {
			if program.Locals[local].Function == -1 && !program.Locals[local].Global {
				program.Locals[local].Function = index
			}
		}
	}
	for index := range program.Functions {
		function := &program.Functions[index]
		if !function.Suspends() {
			continue
		}
		if function.NestedFrame || function.FrameIdentity != 0 {
			return &AsyncError{
				Site: function.AsyncSite,
				What: suspending(*function, "nested declarations need a canonical suspension environment"),
			}
		}
		normalizer := asyncNormalizer{program: program, function: index}
		completion := asyncCompletion{normalizer: &normalizer, loops: map[int]bool{}, names: map[int]string{}}
		completed := completion.statements(function.Body)
		body, statementsError := normalizer.statements(append(completion.locals, completed...))
		if statementsError != nil {
			return statementsError
		}
		var cells []int
		for local, declared := range program.Locals {
			if !declared.Global && declared.Function == index {
				if declared.Type == ir.MaybeBoolean {
					return &AsyncError{
						Site: function.AsyncSite,
						What: suspending(*function, "slots holding boolean or undefined are not yet proven"),
					}
				}
				if declared.Captured && !declared.IterationCell {
					program.Locals[local].Preallocated = true
					program.Locals[local].EnvironmentCell = true
				}
				cells = append(cells, local)
			}
		}
		slices.Sort(cells)
		function.FrameEnvironment = cells
		// Replace the lexical capture site with its suspension-capable environment layout.
		if len(body) > 0 {
			if _, ok := body[0].(ir.AllocateEnvironment); ok {
				body = body[1:]
			}
		}
		function.Body = append([]ir.Statement{ir.AllocateEnvironment{Cells: cells}}, body...)
	}
	if program.HasAsync() {
		program.Generated = ir.AsyncGeneratedTypes()
	}
	return nil
}

type asyncNormalizer struct {
	program  *ir.Program
	function int
	failure  error
}

var awaitType = reflect.TypeOf(ir.Await{})
var yieldType = reflect.TypeOf(ir.Yield{})

// suspending names what a stop is about: an async function's, or a generator's.
func suspending(function ir.Function, what string) string {
	if function.Generator {
		return "generator " + what
	}
	return "async " + what
}

// containsAwait finds a suspension: an await, or a generator's yield.
func containsAwait(value reflect.Value) bool {
	if !value.IsValid() {
		return false
	}
	if value.Type() == awaitType || value.Type() == yieldType {
		return true
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		return !value.IsNil() && containsAwait(value.Elem())
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			if containsAwait(value.Field(index)) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			if containsAwait(value.Index(index)) {
				return true
			}
		}
	}
	return false
}

func (normalizer *asyncNormalizer) temporary(of ir.Type) int {
	local := len(normalizer.program.Locals)
	normalizer.program.Locals = append(
		normalizer.program.Locals,
		ir.Local{Name: "suspension", Type: of, Function: normalizer.function},
	)
	return local
}

// snapshot holds value in a new local, so a later suspension can't change what it read. It returns the
// read and the statement that must run before it.
func (normalizer *asyncNormalizer) snapshot(value ir.Expression) (ir.Expression, []ir.Statement) {
	if value.Type() == 0 {
		return ir.Undefined{}, []ir.Statement{ir.Evaluate{Value: value}}
	}
	local := normalizer.temporary(value.Type())
	return ir.Read{Local: local, Of: value.Type()}, []ir.Statement{ir.Declare{Local: local, Value: value}}
}

// expression exposes the suspensions inside value. It returns the expression to read in value's place
// and the statements that must run before it, in order.
func (normalizer *asyncNormalizer) expression(value ir.Expression, snapshot bool) (ir.Expression, []ir.Statement) {
	if value == nil {
		return nil, nil
	}
	suspends := containsAwait(reflect.ValueOf(value))
	if !suspends {
		if snapshot {
			return normalizer.snapshot(value)
		}
		return value, nil
	}
	// A structural method needs a bound receiver and callee snapshot together.
	// Do not silently turn that operation into a plain property read.
	var methodOperand bool
	inspectAsyncIr(reflect.ValueOf(value), func(node any) {
		if property, ok := node.(ir.Property); ok && property.Method {
			methodOperand = true
		}
	})
	if methodOperand {
		normalizer.failure = normalizer.errorAt(
			reflect.ValueOf(value),
			"await among structural method operands is not yet proven",
		)
	}
	var before []ir.Statement
	switch typed := value.(type) {
	case ir.BoundMethod:
		// The lookup and nullish guard must precede a suspending fixed operand.
		// Generic operand normalization would move that operand before both.
		normalizer.failure = normalizer.errorAt(
			reflect.ValueOf(typed),
			"suspension inside method binding operands is not yet proven",
		)
		return typed, before
	case ir.Effects:
		body, statementsError := normalizer.statements(typed.Body)
		if statementsError != nil {
			normalizer.failure = statementsError
			return typed, before
		}
		result, resultBefore := normalizer.expression(typed.Result, snapshot)
		return result, append(body, resultBefore...)
	case ir.Logical, ir.LogicalAssignment:
		normalizer.failure = normalizer.errorAt(
			reflect.ValueOf(typed),
			"await inside value-preserving logical operands is not yet proven",
		)
		return typed, before
	case ir.ArrayLiteral:
		for index, spread := range typed.Spread {
			if spread {
				typed.Elements[index] = ir.ArraySlice{Array: typed.Elements[index], Element: typed.Element}
			}
		}
		return normalizer.copiedOperands(typed, snapshot)
	case ir.ObjectLiteral:
		if typed.Spread != nil {
			typed.Spread = ir.ObjectLiteral{
				Spread:               typed.Spread,
				NoReuse:              true,
				SpreadMaybeUndefined: typed.SpreadMaybeUndefined,
				Empty:                typed.Empty,
			}
		}
		return normalizer.copiedOperands(typed, snapshot)
	case ir.Await:
		operand, operandBefore := normalizer.expression(typed.Value, true)
		awaited, awaitBefore := normalizer.snapshot(ir.Await{Value: operand, Of: typed.Of, Site: typed.Site})
		return awaited, append(operandBefore, awaitBefore...)
	case ir.Conditional:
		condition, conditionBefore := normalizer.expression(typed.Condition, true)
		before = append(before, conditionBefore...)
		local := normalizer.temporary(typed.Type())
		before = append(before, ir.Declare{Local: local})
		yes, consequent := normalizer.expression(typed.WhenTrue, false)
		no, alternate := normalizer.expression(typed.WhenNot, false)
		consequent = append(consequent, ir.Assign{Local: local, Value: yes})
		alternate = append(alternate, ir.Assign{Local: local, Value: no})
		before = append(before, ir.If{Condition: condition, Then: consequent, Else: alternate})
		return ir.Read{Local: local, Of: typed.Type()}, before
	case ir.Coalesce:
		held, heldBefore := normalizer.expression(typed.Value, true)
		before = append(before, heldBefore...)
		// The split's test is ?? 's own idea of missing, as both backends emit Coalesce: a number or
		// boolean pair holds no null (lowering boxes number | null into a Union), so for it missing is not
		// present; a Union holds null as its own box and a nullable reference as a null pointer, so for
		// those it's undefined or null. A test narrower than that sends a null to the present arm
		// (#wkfwexm: x ?? await g() with x null read 0 natively where Node read g()'s value).
		var absent ir.Expression
		switch {
		case held.Type().IsMaybe():
			absent = ir.IsUndefined{Value: held}
		case held.Type().IsReference():
			absent = ir.Binary{Operator: ir.Or, Left: ir.IsUndefined{Value: held}, Right: ir.IsNull{Value: held}}
		case held.Type() == typed.Of:
			// A plain number or boolean is never missing, so ?? never evaluates its fallback, and the
			// fallback's await never runs: the left side is what ?? makes.
			return held, before
		default:
			normalizer.failure = normalizer.errorAt(reflect.ValueOf(typed), suspending(
				normalizer.program.Functions[normalizer.function],
				"await in the fallback of a ?? whose plain left side converts to another type is not yet proven",
			))
			return typed, before
		}
		local := normalizer.temporary(typed.Of)
		result := ir.Read{Local: local, Of: typed.Of}
		before = append(before, ir.Declare{Local: local})
		fallback, missing := normalizer.expression(typed.Fallback, false)
		if typed.Panic != nil {
			message, messageBefore := normalizer.expression(typed.Panic, false)
			missing = append(missing, messageBefore...)
			missing = append(missing, ir.Panic{Message: message})
		} else {
			missing = append(missing, ir.Assign{Local: local, Value: fallback})
		}
		// The present arm makes what ?? makes from a present value, through Coalesce's own conversion, and
		// never reads result, which is the local it's assigning: if the test above and Coalesce ever
		// disagree again, it stops loudly instead of reading an unset local.
		index := len(normalizer.program.Strings)
		normalizer.program.Strings = append(
			normalizer.program.Strings,
			"compiler bug: a ?? split by suspension found its left side missing in the present arm",
		)
		present := []ir.Statement{ir.Assign{
			Local: local,
			Value: ir.Coalesce{Value: held, Panic: ir.StringConstant{Index: index}, Of: typed.Of},
		}}
		before = append(before, ir.If{Condition: absent, Then: missing, Else: present})
		return result, before
	case ir.Binary:
		if typed.Operator == ir.And || typed.Operator == ir.Or {
			if typed.Left.Type() == ir.MaybeBoolean || typed.Right.Type() == ir.MaybeBoolean {
				normalizer.failure = normalizer.errorAt(
					reflect.ValueOf(typed),
					"await inside maybe-boolean logical operands is not yet proven",
				)
				return typed, before
			}
			condition, conditionBefore := normalizer.expression(typed.Left, false)
			before = append(before, conditionBefore...)
			local := normalizer.temporary(ir.Boolean)
			before = append(before, ir.Declare{Local: local, Value: condition})
			right, body := normalizer.expression(typed.Right, false)
			body = append(body, ir.Assign{Local: local, Value: right})
			condition = ir.Read{Local: local, Of: ir.Boolean}
			if typed.Operator == ir.Or {
				condition = ir.Unary{Operator: ir.Not, Operand: condition}
			}
			before = append(before, ir.If{Condition: condition, Then: body})
			return ir.Read{Local: local, Of: ir.Boolean}, before
		}
	}
	return normalizer.copiedOperands(value, snapshot)
}

// copiedOperands is value with its operands normalized by operands, held in a snapshot when asked,
// and the statements that must run before it.
func (normalizer *asyncNormalizer) copiedOperands(
	value ir.Expression,
	snapshot bool,
) (ir.Expression, []ir.Statement) {
	changed, before := normalizer.expressionOperands(value)
	if !snapshot {
		return changed, before
	}
	held, heldBefore := normalizer.snapshot(changed)
	return held, append(before, heldBefore...)
}

// expressionOperands is operands for an expression, with the copy's type the expression's own.
func (normalizer *asyncNormalizer) expressionOperands(value ir.Expression) (ir.Expression, []ir.Statement) {
	copied, before := normalizer.operands(reflect.ValueOf(value))
	changed, ok := copied.Interface().(ir.Expression)
	if !ok {
		// Invariant: operands copies a value into one of its own type, and value's type is an ir.Expression.
		panic("flow: copying an expression's operands changed its type")
	}
	return changed, before
}

// statementOperands is operands for a statement, with the copy's type the statement's own.
func (normalizer *asyncNormalizer) statementOperands(value ir.Statement) (ir.Statement, []ir.Statement) {
	copied, before := normalizer.operands(reflect.ValueOf(value))
	changed, ok := copied.Interface().(ir.Statement)
	if !ok {
		// Invariant: operands copies a value into one of its own type, and value's type is an ir.Statement.
		panic("flow: copying a statement's operands changed its type")
	}
	return changed, before
}

// operands walks the IR's evaluation-ordered fields. It copies IR, never lowers source. It returns the
// copy and the statements its operands' suspensions must run first, in the order the fields stand.
func (normalizer *asyncNormalizer) operands(value reflect.Value) (reflect.Value, []ir.Statement) {
	if value.Kind() == reflect.Interface {
		if value.IsNil() {
			return value, nil
		}
		if expression, ok := value.Interface().(ir.Expression); ok {
			changed, before := normalizer.expression(expression, true)
			result := reflect.New(value.Type()).Elem()
			if changed != nil {
				result.Set(reflect.ValueOf(changed))
			}
			return result, before
		}
		result := reflect.New(value.Type()).Elem()
		element, before := normalizer.operands(value.Elem())
		result.Set(element)
		return result, before
	}
	var before []ir.Statement
	switch value.Kind() {
	case reflect.Struct:
		result := reflect.New(value.Type()).Elem()
		for index := 0; index < value.NumField(); index++ {
			field, fieldBefore := normalizer.operands(value.Field(index))
			before = append(before, fieldBefore...)
			result.Field(index).Set(field)
		}
		return result, before
	case reflect.Slice:
		if value.IsNil() {
			return value, nil
		}
		result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for index := 0; index < value.Len(); index++ {
			element, elementBefore := normalizer.operands(value.Index(index))
			before = append(before, elementBefore...)
			result.Index(index).Set(element)
		}
		return result, before
	case reflect.Array:
		result := reflect.New(value.Type()).Elem()
		for index := 0; index < value.Len(); index++ {
			element, elementBefore := normalizer.operands(value.Index(index))
			before = append(before, elementBefore...)
			result.Index(index).Set(element)
		}
		return result, before
	}
	return value, nil
}

func (normalizer *asyncNormalizer) statements(statements []ir.Statement) ([]ir.Statement, error) {
	var out []ir.Statement
	for _, statement := range statements {
		var before []ir.Statement
		var statementsError error
		switch typed := statement.(type) {
		case ir.Return:
			value, valueBefore := normalizer.expression(typed.Value, true)
			before = append(before, valueBefore...)
			typed.Value = value
			statement = typed
		case ir.If:
			condition, conditionBefore := normalizer.expression(typed.Condition, true)
			before = append(before, conditionBefore...)
			typed.Condition = condition
			typed.Then, statementsError = normalizer.statements(typed.Then)
			if statementsError == nil {
				typed.Else, statementsError = normalizer.statements(typed.Else)
			}
			statement = typed
		case ir.Loop:
			// Body declarations (including nested blocks and catch bindings) are
			// new bindings on each execution, just like for-header bindings.
			mark := func(local int) {
				if normalizer.program.Locals[local].Captured {
					normalizer.program.Locals[local].IterationCell = true
					normalizer.program.Locals[local].EnvironmentCell = false
				}
			}
			inspectAsyncIr(reflect.ValueOf([][]ir.Statement{typed.Test, typed.Body, typed.Update}), func(node any) {
				switch binding := node.(type) {
				case ir.Declare:
					mark(binding.Local)
				case ir.Try:
					if binding.HasCatch && binding.CatchLocal >= 0 {
						mark(binding.CatchLocal)
					}
				}
			})
			var copies []ir.Statement
			for _, local := range typed.PerIteration {
				mark(local)
				if normalizer.program.Locals[local].Captured {
					copies = append(copies, ir.Declare{
						Local:    local,
						CopyCell: true,
						Value:    ir.Read{Local: local, Of: normalizer.program.Locals[local].Type},
					})
				}
			}
			typed.Update = append(copies, typed.Update...)
			typed.PerIteration = nil
			condition, test := normalizer.expression(typed.Condition, true)
			typed.Test = append(typed.Test, test...)
			typed.Condition = condition
			typed.Body, statementsError = normalizer.statements(typed.Body)
			if statementsError == nil {
				typed.Update, statementsError = normalizer.statements(typed.Update)
			}
			statement = typed
		case ir.Block:
			typed.Body, statementsError = normalizer.statements(typed.Body)
			statement = typed
		case ir.Try:
			if typed.HasFinally {
				return nil, normalizer.errorAt(reflect.ValueOf(typed), "async finally escaped completion normalization")
			}
			typed.Body, statementsError = normalizer.statements(typed.Body)
			if statementsError == nil {
				typed.Catch, statementsError = normalizer.statements(typed.Catch)
			}
			statement = typed
		case ir.Labeled:
			typed.Body, statementsError = normalizer.statements(typed.Body)
			statement = typed
		case ir.Evaluate:
			if yield, ok := typed.Value.(ir.Yield); ok {
				// The yielded value is a snapshot, so the yield's own instruction is a read that can't
				// throw (flow.Build's yield) and the value is held by a cell until it is handed over.
				yielded, yieldedBefore := normalizer.expression(yield.Value, true)
				before = append(before, yieldedBefore...)
				yield.Value = yielded
				statement = ir.Evaluate{Value: yield}
				break
			}
			if containsAwait(reflect.ValueOf(statement)) {
				changed, changedBefore := normalizer.statementOperands(statement)
				before = append(before, changedBefore...)
				statement = changed
			}
		case ir.ForOf:
			if typed.RegexIterator || (typed.Iterable.Type() != ir.Array &&
				typed.Iterable.Type() != ir.String &&
				typed.Iterable.Type() != ir.Map) || (typed.Pattern != nil && typed.MapPart == "") {
				return nil, normalizer.errorAt(reflect.ValueOf(typed), suspending(
					normalizer.program.Functions[normalizer.function],
					"for-of over this iterable or pattern is not yet proven",
				))
			}
			if typed.Iterable.Type() != ir.Array {
				iterable, iterableBefore := normalizer.expression(typed.Iterable, true)
				before = append(before, iterableBefore...)
				var iterator ir.Expression = ir.StringIterator{Value: iterable}
				element := typed.Element
				if typed.MapPart != "" {
					iterator = ir.CollectionIterator{
						Collection: iterable,
						Part:       typed.MapPart,
						Key:        typed.Key,
						Value:      typed.Value,
					}
					switch typed.MapPart {
					case "keys":
						element = typed.Key
					case "values":
						element = typed.Value
					default:
						element = ir.Object
					}
				}
				held, heldBefore := normalizer.snapshot(iterator)
				before = append(before, heldBefore...)
				stepLocal := normalizer.temporary(ir.Object)
				step := ir.Read{Local: stepLocal, Of: ir.Object}
				body := []ir.Statement{
					ir.Declare{Local: stepLocal, Value: ir.CallClosure{
						Closure: ir.Property{Object: held, Name: "next", Of: ir.Closure},
						Returns: ir.Object,
					}},
					ir.If{
						Condition: ir.Property{Object: step, Name: "done", Of: ir.Boolean},
						Then:      []ir.Statement{ir.Break{}},
					},
				}
				var item ir.Expression = ir.Property{Object: step, Name: "value", Of: element}
				if element == ir.Number {
					item = ir.Unwrap{Value: ir.Property{Object: step, Name: "value", Of: ir.MaybeNumber}}
				}
				if typed.Pattern == nil {
					body = append(body, ir.Declare{Local: typed.Local, Value: item})
				} else {
					for _, binding := range typed.Pattern {
						body = append(body, ir.Declare{Local: binding.Local, Value: ir.Property{
							Object: item,
							Name:   binding.Field,
							Of:     normalizer.program.Locals[binding.Local].Type,
						}})
					}
				}
				body = append(body, typed.Body...)
				normalized, failure := normalizer.statements([]ir.Statement{
					ir.Loop{Labels: typed.Labels, Condition: ir.BooleanConstant{Value: true}, Body: body},
				})
				if failure != nil {
					return nil, failure
				}
				out = append(out, before...)
				out = append(out, normalized...)
				continue
			}
			// Hold the array itself, not a copy or its current length. The next pass
			// observes mutations made while suspended, like an array iterator on Node.
			array, arrayBefore := normalizer.expression(typed.Iterable, true)
			before = append(before, arrayBefore...)
			index := normalizer.temporary(ir.Number)
			position := ir.Read{Local: index, Of: ir.Number}
			before = append(before, ir.Declare{Local: index, Value: ir.NumberConstant{Value: 0}})
			var element ir.Expression = ir.ArrayIndex{Array: array, Index: position, Element: typed.Element}
			if element.Type() != typed.Element {
				// Only numbers and booleans use presence pairs. References already
				// have their element representation, and maybe elements stay maybe.
				element = ir.Unwrap{Value: element}
			}
			loop := ir.Loop{
				Labels:    typed.Labels,
				Condition: ir.Binary{Operator: ir.Less, Left: position, Right: ir.Length{Array: array}},
				Body:      append([]ir.Statement{ir.Declare{Local: typed.Local, Value: element}}, typed.Body...),
				Update: []ir.Statement{ir.Assign{
					Local: index,
					Value: ir.Binary{Operator: ir.Add, Left: position, Right: ir.NumberConstant{Value: 1}},
				}},
			}
			// Loop normalization marks the element declaration as a fresh iteration
			// cell when captured, so closures keep their binding across suspension.
			var normalized []ir.Statement
			normalized, statementsError = normalizer.statements([]ir.Statement{loop})
			if statementsError == nil {
				statement = normalized[0]
			}
		case ir.Switch:
			value, valueBefore := normalizer.expression(typed.Value, true)
			before = append(before, valueBefore...)
			typed.Value = value
			for index := range typed.Cases {
				if containsAwait(reflect.ValueOf(typed.Cases[index].Tests)) {
					return nil, normalizer.errorAt(
						reflect.ValueOf(typed),
						"await in switch case tests is not yet proven",
					)
				}
				typed.Cases[index].Body, statementsError = normalizer.statements(typed.Cases[index].Body)
				if statementsError != nil {
					break
				}
			}
			if statementsError == nil {
				typed.Default, statementsError = normalizer.statements(typed.Default)
			}
			statement = typed
		default:
			if containsAwait(reflect.ValueOf(statement)) {
				changed, changedBefore := normalizer.statementOperands(statement)
				before = append(before, changedBefore...)
				statement = changed
			}
		}
		if statementsError != nil {
			return nil, statementsError
		}
		if normalizer.failure != nil {
			return nil, normalizer.failure
		}
		out = append(out, before...)
		// A void await used for its effects was already emitted by snapshot.
		if evaluated, ok := statement.(ir.Evaluate); ok && evaluated.Value == nil {
			continue
		}
		out = append(out, statement)
	}
	return out, nil
}

func inspectAsyncIr(value reflect.Value, visit func(any)) {
	if !value.IsValid() {
		return
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			inspectAsyncIr(value.Elem(), visit)
		}
	case reflect.Struct:
		visit(value.Interface())
		for index := 0; index < value.NumField(); index++ {
			inspectAsyncIr(value.Field(index), visit)
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			inspectAsyncIr(value.Index(index), visit)
		}
	}
}

// AsyncError preserves the construct's source site across the IR-only pass.
type AsyncError struct {
	Site int
	What string
}

func (asyncError *AsyncError) Error() string { return asyncError.What }
func asyncSourceSite(value reflect.Value) int {
	site := 0
	inspectAsyncIr(value, func(node any) {
		if awaited, ok := node.(ir.Await); ok && site == 0 {
			site = awaited.Site
		}
		if yielded, ok := node.(ir.Yield); ok && site == 0 {
			site = yielded.Site
		}
	})
	return site
}
func (normalizer *asyncNormalizer) errorAt(value reflect.Value, what string) error {
	site := asyncSourceSite(value)
	if site == 0 {
		site = normalizer.program.Functions[normalizer.function].AsyncSite
	}
	return &AsyncError{Site: site, What: what}
}
