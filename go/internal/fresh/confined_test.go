package fresh_test

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// confinedFunction is a function that allocates the array parts, runs between, and returns nothing. kept is a
// global, held a captured variable, error a local, alias another local, keep (function 1) a direct callee that does
// nothing, and callback (function 2) a closure taking one element.
func confinedFunction(between ...ir.Statement) *ir.Program {
	body := []ir.Statement{ir.Declare{Local: 0, Value: ir.ArrayLiteral{}}}
	body = append(body, between...)
	body = append(body, ir.Return{})
	return &ir.Program{
		Locals: []ir.Local{
			{Name: "parts", Type: ir.Array, Function: 0},
			{Name: "kept", Type: ir.Array, Function: -1, Global: true},
			{Name: "held", Type: ir.Array, Function: 0, Captured: true},
			{Name: "alias", Type: ir.Array, Function: 0},
			{Name: "given", Type: ir.Array, Function: 1},
			{Name: "element", Type: ir.Number, Function: 2},
			{Name: "box", Type: ir.Object, Function: 0},
		},
		Functions: []ir.Function{
			{Name: "outline", Body: body},
			{Name: "keep", Parameters: []int{4}, Body: []ir.Statement{ir.Return{}}},
			{
				Name:       "callback",
				Closure:    true,
				Parameters: []int{5},
				Returns:    ir.Number,
				Body:       []ir.Statement{ir.Return{Value: ir.NumberConstant{Value: 1}}},
			},
		},
	}
}

// What hands an allocated array off, asked directly of the escape walk (fresh.Confined, Adamic's ruling on #ga8cxre).
// Slice, push, join, length and an index read call nothing and hand nothing off, so the array stays the function's
// own. Map, filter, forEach, reduce and sort hand the callback the array (its third argument, or the elements to
// sort's comparator), so the walk takes each as a call and the array is handed off, one-parameter callback or not.
// So is the array handed to a call, alone or through an alias, stored in a global, captured by a closure (a
// captured variable), stored into an object a call is then handed, thrown, or returned, alone or inside what's
// returned. And a view made over anything that holds it hands it off (Adamic's ruling (a) on #ga8cxre): a view of
// the array itself, or of a local array holding it, read where the view's value reads that local; a view of a local
// that never holds it leaves it the function's own.
func TestConfined(test *testing.T) {
	test.Parallel()
	parts := ir.Read{Local: 0, Of: ir.Array}
	callback := ir.MakeClosure{Function: 2}
	evaluate := func(value ir.Expression) ir.Statement { return ir.Evaluate{Value: value} }
	for _, row := range []struct {
		name     string
		between  []ir.Statement
		returns  ir.Expression
		views    []ir.Expression
		confined bool
	}{
		{"nothing", nil, nil, nil, true},
		{
			"slice",
			[]ir.Statement{
				evaluate(ir.ArraySlice{
					Array:     parts,
					Arguments: []ir.Expression{ir.NumberConstant{Value: 0}},
					Element:   ir.Number,
				}),
			},
			nil,
			nil,
			true,
		},
		{
			"push",
			[]ir.Statement{
				evaluate(ir.ArrayPush{Array: parts, Value: ir.NumberConstant{Value: 1}, Element: ir.Number}),
			},
			nil,
			nil,
			true,
		},
		{
			"join",
			[]ir.Statement{
				evaluate(ir.ArrayJoin{Array: parts, Separator: ir.StringConstant{Index: 0}, Element: ir.Number}),
			},
			nil,
			nil,
			true,
		},
		{"length", []ir.Statement{evaluate(ir.Length{Array: parts})}, nil, nil, true},
		{
			"index read",
			[]ir.Statement{
				evaluate(ir.ArrayIndex{Array: parts, Index: ir.NumberConstant{Value: 0}, Element: ir.Number}),
			},
			nil,
			nil,
			true,
		},
		{
			"map",
			[]ir.Statement{
				evaluate(ir.ArrayMap{Array: parts, Callback: callback, Element: ir.Number, Result: ir.Number}),
			},
			nil,
			nil,
			false,
		},
		{
			"filter",
			[]ir.Statement{
				evaluate(ir.ArrayVisit{
					Method:   "filter",
					Array:    parts,
					Callback: callback,
					Element:  ir.Number,
					Returns:  ir.Boolean,
				}),
			},
			nil,
			nil,
			false,
		},
		{
			"forEach",
			[]ir.Statement{
				evaluate(ir.ArrayVisit{Method: "forEach", Array: parts, Callback: callback, Element: ir.Number}),
			},
			nil,
			nil,
			false,
		},
		{
			"reduce",
			[]ir.Statement{
				evaluate(ir.ArrayReduce{
					Array:    parts,
					Callback: callback,
					Initial:  ir.NumberConstant{Value: 0},
					Element:  ir.Number,
					Result:   ir.Number,
				}),
			},
			nil,
			nil,
			false,
		},
		{
			"sort",
			[]ir.Statement{evaluate(ir.ArraySort{Array: parts, Callback: callback, Element: ir.Number})},
			nil,
			nil,
			false,
		},
		{
			"handed to a call",
			[]ir.Statement{evaluate(ir.Call{Function: 1, Arguments: []ir.Expression{parts}})},
			nil,
			nil,
			false,
		},
		{
			"an alias handed to a call",
			[]ir.Statement{
				ir.Declare{Local: 3, Value: parts},
				evaluate(ir.Call{Function: 1, Arguments: []ir.Expression{ir.Read{Local: 3, Of: ir.Array}}}),
			},
			nil,
			nil,
			false,
		},
		{"stored in a global", []ir.Statement{ir.Assign{Local: 1, Value: parts}}, nil, nil, false},
		{"captured by a closure", []ir.Statement{ir.Declare{Local: 2, Value: parts}}, nil, nil, false},
		{
			"inside an object handed to a call",
			[]ir.Statement{
				ir.Declare{Local: 6, Value: ir.ObjectLiteral{Fields: []ir.Field{{Name: "parts", Value: parts}}}},
				evaluate(ir.Call{Function: 1, Arguments: []ir.Expression{ir.Read{Local: 6, Of: ir.Object}}}),
			},
			nil,
			nil,
			false,
		},
		{"thrown", []ir.Statement{ir.Throw{Value: parts}}, nil, nil, false},
		{"returned", nil, parts, nil, false},
		{
			"returned inside an object",
			nil,
			ir.ObjectLiteral{Fields: []ir.Field{{Name: "parts", Value: parts}}},
			nil,
			false,
		},
		{
			"viewed",
			[]ir.Statement{ir.Declare{Local: 3, Value: parts}},
			nil,
			[]ir.Expression{ir.CheckedCast{Value: parts}},
			false,
		},
		{
			"held by a viewed local",
			[]ir.Statement{
				ir.Declare{Local: 3, Value: ir.ArrayLiteral{Elements: []ir.Expression{parts}}},
				ir.Evaluate{Value: ir.Length{Array: ir.Read{Local: 3, Of: ir.Array}}},
			},
			nil,
			[]ir.Expression{ir.ArraySlice{Array: ir.Read{Local: 3, Of: ir.Array}}},
			false,
		},
		{
			"beside a viewed local that never holds it",
			[]ir.Statement{
				ir.Declare{Local: 3, Value: ir.ArrayLiteral{}},
				ir.Evaluate{Value: ir.Length{Array: ir.Read{Local: 3, Of: ir.Array}}},
			},
			nil,
			[]ir.Expression{ir.Read{Local: 3, Of: ir.Array}},
			true,
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			program := confinedFunction(row.between...)
			if row.returns != nil {
				function := &program.Functions[0]
				function.Returns = row.returns.Type()
				function.Body[len(function.Body)-1] = ir.Return{Value: row.returns}
			}
			if got := fresh.Confined(program, 0, &program.Functions[0].Body[0], row.views); got != row.confined {
				test.Errorf("Confined = %v, want %v", got, row.confined)
			}
		})
	}
}

// What the walk can't judge answers that the object may escape: a statement that isn't the allocation, and an
// allocation into a global, which escapes as it's made.
func TestConfinedFailsClosed(test *testing.T) {
	test.Parallel()
	program := confinedFunction(ir.Evaluate{Value: ir.Length{Array: ir.Read{Local: 0, Of: ir.Array}}})
	if fresh.Confined(program, 0, &program.Functions[0].Body[1], nil) {
		test.Error("a statement that isn't the allocation: Confined = true, want false")
	}
	program = confinedFunction()
	program.Functions[0].Body[0] = ir.Declare{Local: 1, Value: ir.ArrayLiteral{}}
	if fresh.Confined(program, 0, &program.Functions[0].Body[0], nil) {
		test.Error("an allocation into a global: Confined = true, want false")
	}
}
