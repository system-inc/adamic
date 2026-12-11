package flow

import "github.com/system-inc/adamic/go/compiler/ir"

// Async completions are executable ordinary IR, rather than the conservative Choose
// edges used to analyze synchronous finally. Each finally has its own selector and
// payload cells, so an await or a nested try cannot overwrite an outer completion.
type asyncCompletion struct {
	normalizer      *asyncNormalizer
	next            int
	source, emitted []int
	loops           map[int]bool
	names           map[int]string
	attempts        []*asyncFinally
	locals          []ir.Statement
}
type asyncFinally struct {
	boundary, selector int
	outside            map[int]bool
	exits              []asyncExit
}
type asyncExit struct {
	statement ir.Statement
	target    int
}

func (completion *asyncCompletion) temporary(of ir.Type) int {
	local := completion.normalizer.temporary(of)
	completion.locals = append(completion.locals, ir.Declare{Local: local})
	return local
}

func (completion *asyncCompletion) id() int { completion.next++; return completion.next }
func (completion *asyncCompletion) read(local int) ir.Read {
	return ir.Read{Local: local, Of: completion.normalizer.program.Locals[local].Type}
}

// Named wrappers participate in lexical lookup, but never in an unlabeled break's depth.
func (completion *asyncCompletion) target(label string, depth int, continued bool) int {
	remaining := depth
	for index := len(completion.source) - 1; index >= 0; index-- {
		id := completion.source[index]
		if label != "" {
			if completion.names[id] == label {
				return id
			}
			continue
		}
		if completion.names[id] != "" || (continued && !completion.loops[id]) {
			continue
		}
		if remaining == 0 {
			return id
		}
		remaining--
	}
	// Invariant: lower gives a break or continue only a target that encloses it in its own function.
	panic("async completion target outside function")
}
func (completion *asyncCompletion) depth(target int) int {
	depth := 0
	for index := len(completion.emitted) - 1; index >= 0; index-- {
		id := completion.emitted[index]
		if completion.names[id] != "" {
			continue
		}
		if id == target {
			return depth
		}
		depth++
	}
	// Invariant: every target asked for is a breakable or a finally still open on the emitted stack.
	panic("async completion target outside function")
}
func (completion *asyncCompletion) abrupt(statement ir.Statement, target int) []ir.Statement {
	if _, ok := statement.(ir.Throw); ok {
		return []ir.Statement{statement}
	}
	for index := len(completion.attempts) - 1; index >= 0; index-- {
		attempt := completion.attempts[index]
		if target != 0 && !attempt.outside[target] {
			continue
		}
		var before []ir.Statement
		exit := statement
		if returned, ok := statement.(ir.Return); ok && returned.Value != nil {
			if returned.Value.Type() == 0 {
				before = append(before, ir.Evaluate(returned))
				exit = ir.Return{}
			} else {
				local := completion.temporary(returned.Value.Type())
				completion.normalizer.program.Locals[local].Name = "pending return"
				before = append(before, ir.Assign{Local: local, Value: returned.Value})
				exit = ir.Return{Value: completion.read(local)}
			}
		}
		attempt.exits = append(attempt.exits, asyncExit{exit, target})
		before = append(
			before,
			ir.Assign{Local: attempt.selector, Value: ir.NumberConstant{Value: float64(len(attempt.exits))}},
			ir.Break{Depth: completion.depth(attempt.boundary)},
		)
		return before
	}
	if _, ok := statement.(ir.Break); ok {
		if name := completion.names[target]; name != "" {
			return []ir.Statement{ir.Break{Label: name}}
		}
		return []ir.Statement{ir.Break{Depth: completion.depth(target)}}
	}
	return []ir.Statement{statement}
}
func (completion *asyncCompletion) statements(body []ir.Statement) []ir.Statement {
	var out []ir.Statement
	for _, statement := range body {
		switch value := statement.(type) {
		case ir.Return:
			out = append(out, completion.abrupt(value, 0)...)
			continue
		case ir.Break:
			out = append(out, completion.abrupt(value, completion.target(value.Label, value.Depth, false))...)
			continue
		case ir.Continue:
			target := completion.target(value.Label, 0, true)
			out = append(out, completion.abrupt(value, target)...)
			continue
		case ir.If:
			value.Then = completion.statements(value.Then)
			value.Else = completion.statements(value.Else)
			statement = value
		case ir.Block:
			value.Body = completion.statements(value.Body)
			statement = value
		case ir.Loop, ir.ForOf, ir.Switch, ir.Labeled:
			id := completion.id()
			completion.source = append(completion.source, id)
			completion.emitted = append(completion.emitted, id)
			switch value := value.(type) {
			case ir.Labeled:
				completion.names[id] = value.Name
				value.Body = completion.statements(value.Body)
				statement = value
			case ir.Loop:
				completion.loops[id] = true
				value.Body = completion.statements(value.Body)
				value.Test = completion.statements(value.Test)
				value.Update = completion.statements(value.Update)
				statement = value
			case ir.ForOf:
				completion.loops[id] = true
				value.Body = completion.statements(value.Body)
				statement = value
			case ir.Switch:
				for index := range value.Cases {
					value.Cases[index].Body = completion.statements(value.Cases[index].Body)
				}
				value.Default = completion.statements(value.Default)
				statement = value
			case ir.AllocateEnvironment, ir.Assign, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Declare,
				ir.Evaluate, ir.If, ir.Panic, ir.Return, ir.SetIndex, ir.SetProperty, ir.SourceLine, ir.Throw,
				ir.Try, ir.WriteLine:
				// The case around this switch lets in only the four statements above.
			}
			completion.source = completion.source[:len(completion.source)-1]
			completion.emitted = completion.emitted[:len(completion.emitted)-1]
		case ir.Try:
			if !value.HasFinally {
				value.Body = completion.statements(value.Body)
				value.Catch = completion.statements(value.Catch)
				statement = value
				break
			}
			selector := completion.temporary(ir.Number)
			caught := completion.normalizer.temporary(ir.Object)
			payload := completion.temporary(ir.Object)
			attempt := &asyncFinally{boundary: completion.id(), selector: selector, outside: map[int]bool{}}
			for _, id := range completion.source {
				attempt.outside[id] = true
			}
			completion.emitted = append(completion.emitted, attempt.boundary)
			completion.attempts = append(completion.attempts, attempt)
			inner := value
			inner.HasFinally = false
			inner.Finally = nil
			inner.Body = completion.statements(inner.Body)
			inner.Catch = completion.statements(inner.Catch)
			completion.attempts = completion.attempts[:len(completion.attempts)-1]
			// The wrapper catches both explicit throws and rejection/throw edges from
			// the original body and catch. Its payload is separate from frame->error.
			attempt.exits = append(attempt.exits, asyncExit{statement: ir.Throw{Value: completion.read(payload)}})
			guardedBody := []ir.Statement{inner}
			if !inner.HasCatch {
				guardedBody = inner.Body
			}
			guarded := ir.Try{Body: guardedBody, HasCatch: true, CatchLocal: caught, Catch: []ir.Statement{
				ir.Assign{Local: payload, Value: completion.read(caught)},
				ir.Assign{Local: selector, Value: ir.NumberConstant{Value: float64(len(attempt.exits))}},
			}}
			out = append(
				out,
				ir.Assign{Local: selector, Value: ir.NumberConstant{Value: 0}},
				ir.Switch{Value: ir.BooleanConstant{Value: true}, Default: []ir.Statement{guarded}},
			)
			completion.emitted = completion.emitted[:len(completion.emitted)-1]
			out = append(out, completion.statements(value.Finally)...)
			// Dispatch uses no synthetic breakable, so original break depths remain
			// valid. An abrupt finally never reaches this pending dispatch.
			for index, exit := range attempt.exits {
				out = append(out, ir.If{Condition: ir.Binary{
					Operator: ir.Equal,
					Left:     completion.read(selector),
					Right:    ir.NumberConstant{Value: float64(index + 1)},
				}, Then: completion.abrupt(exit.statement, exit.target)})
			}
			continue
		case ir.AllocateEnvironment, ir.Assign, ir.Debugger, ir.Declare, ir.Evaluate, ir.Panic, ir.SetIndex,
			ir.SetProperty, ir.SourceLine, ir.Throw, ir.WriteLine:
			// None of these holds a body or leaves for a target a finally must route, so each stands as written.
		}
		out = append(out, statement)
	}
	return out
}
