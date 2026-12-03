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
// Mutates: program the pass rewrites in place: its functions, main body, async entry and locals.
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

// snapshot holds value in a new local, so a later suspension can't change what it read.
//
// Mutates: out gains the statement that evaluates value, which must run before the returned read.
func (normalizer *asyncNormalizer) snapshot(value ir.Expression, out *[]ir.Statement) ir.Expression {
	if value.Type() == 0 {
		*out = append(*out, ir.Evaluate{Value: value})
		return ir.Undefined{}
	}
	local := normalizer.temporary(value.Type())
	*out = append(*out, ir.Declare{Local: local, Value: value})
	return ir.Read{Local: local, Of: value.Type()}
}

// expression exposes the suspensions inside value, as statements that run before the expression it returns.
//
// Mutates: out gains the statements that must run before the returned expression is read.
func (normalizer *asyncNormalizer) expression(value ir.Expression, out *[]ir.Statement, snapshot bool) ir.Expression {
	if value == nil {
		return nil
	}
	suspends := containsAwait(reflect.ValueOf(value))
	if !suspends {
		if snapshot {
			return normalizer.snapshot(value, out)
		}
		return value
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
	switch typed := value.(type) {
	case ir.BoundMethod:
		// The lookup and nullish guard must precede a suspending fixed operand.
		// Generic operand normalization would move that operand before both.
		normalizer.failure = normalizer.errorAt(
			reflect.ValueOf(typed),
			"suspension inside method binding operands is not yet proven",
		)
		return typed
	case ir.Effects:
		body, statementsError := normalizer.statements(typed.Body)
		if statementsError != nil {
			normalizer.failure = statementsError
			return typed
		}
		*out = append(*out, body...)
		return normalizer.expression(typed.Result, out, snapshot)
	case ir.Logical, ir.LogicalAssignment:
		normalizer.failure = normalizer.errorAt(
			reflect.ValueOf(typed),
			"await inside value-preserving logical operands is not yet proven",
		)
		return typed
	case ir.ArrayLiteral:
		for index, spread := range typed.Spread {
			if spread {
				typed.Elements[index] = ir.ArraySlice{Array: typed.Elements[index], Element: typed.Element}
			}
		}
		changed := normalizer.expressionOperands(typed, out)
		if snapshot {
			return normalizer.snapshot(changed, out)
		}
		return changed
	case ir.ObjectLiteral:
		if typed.Spread != nil {
			typed.Spread = ir.ObjectLiteral{
				Spread:               typed.Spread,
				NoReuse:              true,
				SpreadMaybeUndefined: typed.SpreadMaybeUndefined,
				Empty:                typed.Empty,
			}
		}
		changed := normalizer.expressionOperands(typed, out)
		if snapshot {
			return normalizer.snapshot(changed, out)
		}
		return changed
	case ir.Await:
		operand := normalizer.expression(typed.Value, out, true)
		return normalizer.snapshot(ir.Await{Value: operand, Of: typed.Of, Site: typed.Site}, out)
	case ir.Conditional:
		condition := normalizer.expression(typed.Condition, out, true)
		local := normalizer.temporary(typed.Type())
		*out = append(*out, ir.Declare{Local: local})
		var consequent []ir.Statement
		var alternate []ir.Statement
		yes := normalizer.expression(typed.WhenTrue, &consequent, false)
		no := normalizer.expression(typed.WhenNot, &alternate, false)
		consequent = append(consequent, ir.Assign{Local: local, Value: yes})
		alternate = append(alternate, ir.Assign{Local: local, Value: no})
		*out = append(*out, ir.If{Condition: condition, Then: consequent, Else: alternate})
		return ir.Read{Local: local, Of: typed.Type()}
	case ir.Coalesce:
		held := normalizer.expression(typed.Value, out, true)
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
			return held
		default:
			normalizer.failure = normalizer.errorAt(reflect.ValueOf(typed), suspending(
				normalizer.program.Functions[normalizer.function],
				"await in the fallback of a ?? whose plain left side converts to another type is not yet proven",
			))
			return typed
		}
		local := normalizer.temporary(typed.Of)
		result := ir.Read{Local: local, Of: typed.Of}
		*out = append(*out, ir.Declare{Local: local})
		var missing []ir.Statement
		fallback := normalizer.expression(typed.Fallback, &missing, false)
		if typed.Panic != nil {
			message := normalizer.expression(typed.Panic, &missing, false)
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
		*out = append(*out, ir.If{Condition: absent, Then: missing, Else: present})
		return result
	case ir.Binary:
		if typed.Operator == ir.And || typed.Operator == ir.Or {
			if typed.Left.Type() == ir.MaybeBoolean || typed.Right.Type() == ir.MaybeBoolean {
				normalizer.failure = normalizer.errorAt(
					reflect.ValueOf(typed),
					"await inside maybe-boolean logical operands is not yet proven",
				)
				return typed
			}
			condition := normalizer.expression(typed.Left, out, false)
			local := normalizer.temporary(ir.Boolean)
			*out = append(*out, ir.Declare{Local: local, Value: condition})
			var body []ir.Statement
			right := normalizer.expression(typed.Right, &body, false)
			body = append(body, ir.Assign{Local: local, Value: right})
			condition = ir.Read{Local: local, Of: ir.Boolean}
			if typed.Operator == ir.Or {
				condition = ir.Unary{Operator: ir.Not, Operand: condition}
			}
			*out = append(*out, ir.If{Condition: condition, Then: body})
			return ir.Read{Local: local, Of: ir.Boolean}
		}
	}
	changed := normalizer.expressionOperands(value, out)
	if snapshot {
		return normalizer.snapshot(changed, out)
	}
	return changed
}

// expressionOperands is operands for an expression, with the copy's type the expression's own.
//
// Mutates: out gains the statements that must run before the returned expression is read.
func (normalizer *asyncNormalizer) expressionOperands(value ir.Expression, out *[]ir.Statement) ir.Expression {
	changed, ok := normalizer.operands(reflect.ValueOf(value), out).Interface().(ir.Expression)
	if !ok {
		// Invariant: operands copies a value into one of its own type, and value's type is an ir.Expression.
		panic("flow: copying an expression's operands changed its type")
	}
	return changed
}

// statementOperands is operands for a statement, with the copy's type the statement's own.
//
// Mutates: out gains the statements that must run before the returned statement.
func (normalizer *asyncNormalizer) statementOperands(value ir.Statement, out *[]ir.Statement) ir.Statement {
	changed, ok := normalizer.operands(reflect.ValueOf(value), out).Interface().(ir.Statement)
	if !ok {
		// Invariant: operands copies a value into one of its own type, and value's type is an ir.Statement.
		panic("flow: copying a statement's operands changed its type")
	}
	return changed
}

// operands walks the IR's evaluation-ordered fields. It copies IR, never lowers source.
func (normalizer *asyncNormalizer) operands(value reflect.Value, out *[]ir.Statement) reflect.Value {
	if value.Kind() == reflect.Interface {
		if value.IsNil() {
			return value
		}
		if expression, ok := value.Interface().(ir.Expression); ok {
			changed := normalizer.expression(expression, out, true)
			result := reflect.New(value.Type()).Elem()
			if changed != nil {
				result.Set(reflect.ValueOf(changed))
			}
			return result
		}
		result := reflect.New(value.Type()).Elem()
		result.Set(normalizer.operands(value.Elem(), out))
		return result
	}
	switch value.Kind() {
	case reflect.Struct:
		result := reflect.New(value.Type()).Elem()
		for index := 0; index < value.NumField(); index++ {
			result.Field(index).Set(normalizer.operands(value.Field(index), out))
		}
		return result
	case reflect.Slice:
		if value.IsNil() {
			return value
		}
		result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for index := 0; index < value.Len(); index++ {
			result.Index(index).Set(normalizer.operands(value.Index(index), out))
		}
		return result
	case reflect.Array:
		result := reflect.New(value.Type()).Elem()
		for index := 0; index < value.Len(); index++ {
			result.Index(index).Set(normalizer.operands(value.Index(index), out))
		}
		return result
	}
	return value
}
func (normalizer *asyncNormalizer) statements(statements []ir.Statement) ([]ir.Statement, error) {
	var out []ir.Statement
	for _, statement := range statements {
		var before []ir.Statement
		var statementsError error
		switch typed := statement.(type) {
		case ir.Return:
			typed.Value = normalizer.expression(typed.Value, &before, true)
			statement = typed
		case ir.If:
			typed.Condition = normalizer.expression(typed.Condition, &before, true)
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
			typed.Condition = normalizer.expression(typed.Condition, &typed.Test, true)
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
				yield.Value = normalizer.expression(yield.Value, &before, true)
				statement = ir.Evaluate{Value: yield}
				break
			}
			if containsAwait(reflect.ValueOf(statement)) {
				statement = normalizer.statementOperands(statement, &before)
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
				iterable := normalizer.expression(typed.Iterable, &before, true)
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
				held := normalizer.snapshot(iterator, &before)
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
			array := normalizer.expression(typed.Iterable, &before, true)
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
			typed.Value = normalizer.expression(typed.Value, &before, true)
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
				statement = normalizer.statementOperands(statement, &before)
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
