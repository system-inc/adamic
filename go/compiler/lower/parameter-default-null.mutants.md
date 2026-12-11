# Mutant for the parameter default's undefined test

Applied to go/compiler/lower/lowering_functions.go. Replace

    	prologue = append(prologue, ir.Declare{Local: parameter.local, Value: ir.Conditional{
    		Condition: ir.IsUndefined{Value: incoming},
    		WhenTrue:  fallback,
    		WhenNot:   present,
    		Of:        of,
    	}})

with

    	_ = present
    	prologue = append(prologue, ir.Declare{Local: parameter.local, Value: ir.Coalesce{Value: incoming, Fallback: fallback, Of: of}})

Then `ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle -run 'TestParameterDefaultNullAgrees' -count=1 -v`: number_null.a, string_null.a and effect_on_undefined_only.a go red (a passed null takes the default, as on main be2242c1), and maybe_control.a stays green.

# Mutant (b): unknown, any and open types read as holding no null

In go/compiler/lower/expression.go's mayHoldNull, the one condition the parameter default and the destructured
default share, replace

    return lowering.includesNull(concrete) ||
    	concrete.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsAny|checker.TypeFlagsInstantiable) != 0

with

    return lowering.includesNull(concrete)

Then `ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle -run 'TestParameterDefaultNullAgrees/unknown_param.a' -count=1 -v`: unknown_param.a goes red, since f(null) takes the default (Compiler's must on #1mw3c4x). If unknown_param.a doesn't lower at all, it stops before the default, and this mutant has no witness: say so.
