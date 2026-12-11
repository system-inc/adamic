# Mutants for destructuring defaults (#smqr4vn)

The pins are `TestDestructuringDefaultsAgree` (go/tests/oracle/destructuring_defaults_test.go) over
go/tests/oracle/testdata/destructuring_defaults/, each lowering and agreeing with Node natively, sanitized and
on JavaScript. Run one with:

```
ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle -count=1 -run 'TestDestructuringDefaultsAgree/<program>'
```

## (a) The default evaluated eagerly

go/compiler/lower/lowering_collections.go, `destructuredDefault`. Old:

```go
	chosen := ir.Conditional{Condition: ir.IsUndefined{Value: held}, WhenTrue: fallback, WhenNot: present, Of: of}
```

New:

```go
	chosen := ir.Effects{Body: []ir.Statement{ir.Evaluate{Value: fallback}}, Result: ir.Conditional{Condition: ir.IsUndefined{Value: held}, WhenTrue: fallback, WhenNot: present, Of: of}}
```

Red: `TestDestructuringDefaultsAgree/default_effect.a` on all three backends. fallback runs for a present
field too, and twice for an absent one, so pick prints 1, 103, 105, 0 and a count of 6 where Node prints 1,
101, 102, 0 and 2, and label's order reads a,b,b,c,c where Node's reads b,c.

## (b) ?? in place of the undefined test

go/compiler/lower/lowering_collections.go, `destructuredDefault`. Old:

```go
	chosen := ir.Conditional{Condition: ir.IsUndefined{Value: held}, WhenTrue: fallback, WhenNot: present, Of: of}
```

New (present is otherwise unused, which Go refuses):

```go
	_ = present
	chosen := ir.Coalesce{Value: held, Fallback: fallback, Of: of}
```

Live witness: `TestDestructureUnionAgrees/null/native`, `/sanitized` and
`/javascript`, over go/tests/oracle/testdata/destructure_union_null.a. Union fields
now reach the undefined-only guard. A present null stays null on Node but takes
the default under this mutant. The fixture's adjacent `.mutant.md` spells out the
undefined-or-null condition mutant that was run and caught on all three backends.

## (c) mayHoldNull narrowed to includesNull

go/compiler/lower/expression.go, `mayHoldNull`. Old:

```go
	return lowering.includesNull(concrete) ||
		concrete.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsAny|checker.TypeFlagsInstantiable) != 0
```

New:

```go
	return lowering.includesNull(concrete)
```

There is no destructuring witness for this narrower guard: unknown is held as
Union and deliberately bypasses mayHoldNull because its null sentinel is distinct.
The former unknown refusal is now an agreement in
go/tests/oracle/testdata/destructure_union_former_stops.a. Its live witness is
#1mw3c4x's unknown_param.a, since lowering_functions.go's parameter default calls mayHoldNull too
(parameter-default-null.mutants.md's mutant (b) is this same edit).
