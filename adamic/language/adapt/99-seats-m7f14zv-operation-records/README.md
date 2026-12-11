# Generator operation records

Engine 4 family 22 (#m7f14zv) counted seven NotYet sites. This adapter
clears six, all in writeOperation. It removes the casts at Statement,
Assign's first argument, Yield, Return and Throw. YieldStar's cast stays
in the source but stops being a NotYet: the opcode record narrows its
argument to Expression | undefined, so the cast now removes only
undefined, a run-time check under documentation/rulings.md:30. It fires only if
emitYieldStar records no expression, and its one producer,
visitYieldExpression's yield* arm, passes either a values-helper call or
an expression another transform marked as an iterator, never undefined
(Diagnostics' read, Nov 30 on #m7f14zv). The parser site belongs to the
separate parser head. Diagnostics reads this change and Adamic accepts
it because the emitted JavaScript changes.

Form 1 uses the opcode of the private argument record to narrow its
destructured tuple. Every producer includes the opcode it passes to
emitWorker. Each operation with arguments now allocates one record,
where upstream lines 378 and 379 describe avoiding allocations to reduce
GC overhead. The decoder reads the record's opcode and args fields.

writeYield takes Expression | undefined. emitYieldStar still takes an
optional Expression, while writeYieldStar still takes Expression. Stock
TypeScript rejected widening writeYieldStar at adapted line 3266 with
TS2322. Bare yield* recovery produced a missing identifier and passed a
values-helper call into emitYieldStar on the three tested inputs. The
adapter adds no postfix assertion. emitWorker's indexed stores remain
outside this head (#wm2tr91). The plain probes used push at those stores.

The adapter checks AST owners and exact text for the enum, alias, array
declarations, worker and all thirteen calls, completion signatures,
iterator declaration, decoder and the Yield and Return writers. It
refuses altered or mixed shapes before writing. It preserves line endings
and an already adapted input requires no write. The adapter-table-mentions
gate has no table to audit. OpCode is pinned as an enum declaration.
The planner resolves each worker call by scope and refuses a shadow, as
checked by the refusal h shadowed emitWorker row.

Earlier adapters 99-correctness-axolotl-j and
99-correctness-receiver-transformers pin owners that this adapter then
edits. Their sorted apply steps run once, before this one. Their
standalone replay and restore tools are not invoked on the later tree.

The transformGenerators unit first-stopped at visitorPublic.ts:623:139
(NotYet, "an overloaded function as a value", J-n0rphwc at a1ff6640).
The historical count predicts zero first-stop units cleared. The
site-level census is the check for the six sites cleared here.

The unapplied wrong versions check the Assign statement and assignment
output, Return statement and valued output, YieldStar delegation and
recovery output, and the first comma producer and its emitted statement.
Skipping the Yield body pin should fail the altered-body refusal row,
and removing the scope check should fail the refusal h row.
See the audit's wrong-expected-rows.tsv for the per-row predictions.

Loom owns the base and head site and unit censuses, the whole lane
control and head, stock JS and declaration identity, value counts and
the six wrong-version runs with a control.

Both output runs share stock TypeScript exports plus the real
getOriginalNodeWithoutPredicate implementation from their own identical
utilitiesPublic.ts snapshots. Its body needs no other adapter helper.
