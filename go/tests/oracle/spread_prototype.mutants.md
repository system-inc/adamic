# Mutants for #vjvcnnj's write half

Each is a wrong version of the routing or of the native layout it leans on, planted on top of the head, with the rows it
must turn red. A literal that writes after its spread a name the spread may pass over as a class's prototype getter
lowers as a SpreadWith literal (finishAccessors, spreadWritesPassedGetter), so the write lands as the copy's own key,
appended after the source's, as Node's does. The rows are `TestSpreadPrototypeField/written_after.ts` and
`written_after_fields.ts` (spread_prototype_test.go) and go/compiler/lower's
`TestSpreadWritesPassedGetterRoutesOnlyThatLiteral` (spread_copy_reads_test.go), green at the head first (J-fx8mfd0,
J-9crngbg).

**M1, the routing dropped.** finishAccessors' ObjectLiteral arm never sets SpreadWith on a literal that writes a passed
getter's name (`if false && !expression.SpreadWith && lowering.spreadWritesPassedGetter(expression)`), so the literal stays
the plain copy, laid out on Sized's public shape, which holds no weight, while the stop that guarded it is gone. Red
(J-g7wmhbq): `TestSpreadPrototypeField/written_after.ts` and `written_after_fields.ts`.

**M2, every literal that writes a name routed.** The arm routes any spread literal with a field
(`len(expression.Fields) > 0`). Equivalent in values: adamic_object_spread_with answers what Node's spread does
whichever literal takes it, so every Spread, Reuse and Accessor row in go/compiler/lower and go/tests/oracle stayed green
(J-kjxq362), and the cost is a fresh object built at run time where the copy serves. The routing's precision is held by
a lowering test instead. Red (J-ymn1fbk): `TestSpreadWritesPassedGetterRoutesOnlyThatLiteral/data_field_written`, whose
`{ ...built, label: "x" }` becomes SpreadWith.

**M3a, the SpreadWith arm of uniformFieldOffsets dropped.** go/compiler/native/fields.go no longer gives a SpreadWith
literal's names offset -1 (`if false && literal.SpreadWith`), so written_after_fields' weight keeps the honest literal's
uniform slot 0, where spread_with appends it at 2. Equivalent (J-xwne8se, green): every load or store through a uniform
slot sits behind uniformFieldGuard (go/compiler/native/emit_objects.go:114-122), which tests the object's shape against
the layouts of spread-free object literals (literalShapesHolding, :129-139), and spread_with's shape, interned at run
time (go/compiler/native_runtime/c/object_spread.c:216), is never one of them, so the read takes the by-name fallback.

**M3b, M3a with the guard passing every shape.** uniformFieldGuard returns the slot whenever there is one, so a read of
weight from the routed copy loads slot 0, label's. Red (J-w8mys4g): `TestSpreadPrototypeField/written_after_fields.ts`
alone, the pin seeing a wrong slot natively (its log kept the failing row, not whether the sanitized run printed a
wrong value or a report); written_after.ts, which has no other layout naming weight, stays green. Sized's public fields keep the plain copy's slots and order in spread_with's object
(object_spread.c:177, :190-194, :224-241; object.c:58-80 for the copy), so only an appended name can be read from a
slot it doesn't hold.

**M4, the stop on writing a passed getter's name kept for a spread typed as a union.** Before the write half,
spreadCopiedGetters stopped any literal that writes after its spread a name the spread may pass over as a class's
prototype getter; the write half keeps that stop only for a placeholder (`field.Uninitialized`). The mutant keeps it
too when the spread's type is a union (`field.Uninitialized || union`), so written_after_union_tuple's
`{ ...source, weight: 3 }` over `Source | readonly [number, number]` stops at compile time again, with the parent's
words ("writing weight after the spread in { ...source, weight: 3 }", probe J-mjpcp8m at 41e6c391). Skipping
spreadWritesPassedGetter's routing for a union is equivalent here (J-2b7x8ra, green): the tuple arm doesn't declare
weight, so the union doesn't, and objectLiteral makes the literal SpreadWith at construction (spreadAddsField)
whatever finishAccessors routes; only the lifted stop held it at compile time. Red: `TestSpreadPrototypeWrittenRunTimeStop/written_after_union_tuple.ts`,
whose row wants both backends to print the class arm's `number 3` and then stop, exit 70, with
ir.SpreadWithSourceStop.

Each row below is in the machine form verify's Mutants step runs by its name,
`go/tests/oracle/spread_prototype.mutants.md:<row>`: its patch is the planted text above, applied at the head, and its
Red test goes red. M3a has no row: the form holds a mutant and the one test it turns red, and M3a, equivalent, turns
none red, so its record is J-xwne8se and the reason above.

| Mutant                                          | Patch                                                                         | Red                                                                    | Run                                                                                                                                                                                                                                                                                 |
| ----------------------------------------------- | ----------------------------------------------------------------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| M1, the routing dropped                         | `go/tests/oracle/mutants/spread-prototype/routing-dropped.patch`              | `TestSpreadPrototypeField/written_after.ts`                            | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestSpreadPrototypeField$/^written_after\.ts$'`                               |
| M2, every literal that writes a name routed     | `go/tests/oracle/mutants/spread-prototype/every-written-literal-routed.patch` | `TestSpreadWritesPassedGetterRoutesOnlyThatLiteral/data_field_written` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/lower; go test ./go/compiler/lower/ -count=1 -run '^TestSpreadWritesPassedGetterRoutesOnlyThatLiteral$/^data_field_written$'` |
| M3b, M3a with the guard passing every shape     | `go/tests/oracle/mutants/spread-prototype/guard-passes-every-shape.patch`     | `TestSpreadPrototypeField/written_after_fields.ts`                     | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestSpreadPrototypeField$/^written_after_fields\.ts$'`                        |
| M4, the stop kept for a spread typed as a union | `go/tests/oracle/mutants/spread-prototype/union-write-stop-kept.patch`        | `TestSpreadPrototypeWrittenRunTimeStop/written_after_union_tuple.ts`   | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestSpreadPrototypeWrittenRunTimeStop$/^written_after_union_tuple\.ts$'`      |
