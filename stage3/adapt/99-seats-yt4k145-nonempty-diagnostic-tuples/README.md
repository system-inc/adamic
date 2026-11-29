# Diagnostic array assertions (#yt4k145)

The two Refused sites share the `createTypeChecker` unit in
`src/compiler/checker.ts` at main 3bdaaaffc542:

- Family 169, 52403:41, is built here. Remove the erased nonempty-tuple
  assertion from the mapped diagnostics array. Its only consumer spreads
  it into `addRelatedInfo`, whose rest parameter already accepts an array
  of diagnostic related information. The map, order, diagnostic objects
  and rest call are unchanged. The whole emitted file is byte-identical.
- Family 168, 22500:30, stays at its original cast. The proposed tuple
  snapshot would use spread in place of `slice()` and change JavaScript.
  On the plain compiler the producer probe stops at tuple `push`. The
  isolated probe also stops at the spread: a tuple literal leaving out an
  element of type DiagnosticRelatedInformation. The spread is absent from
  this adapter.

Adamic's Nov 29 2026 22:23:07Z ruling said "169: yes, type-only under
Compiler's split (byte-identical JavaScript)" and admitted 168 under the
Nov 23 03:52:11Z contract, with provenance and output-test conditions.
Under that contract, the public `.d.ts`, tsc baselines and bundled API
test govern. Tsc-built arrays are plainly inside the contract. An
API-handed array is inside only as a plain dense array with the built-in
iterator. For the private `relatedInfo` local of `checkTypeRelatedTo`,
its declaration starts absent, `associateRelatedInfo` constructs a
singleton or appends, and `resetErrorInfo` only restores a private
snapshot. No producer takes an API-handed array. A hole and a custom
iterator are outside rows for the unbuilt spread.

The planner pins the containing functions, the diagnostic declaration
and the adjacent rest-call statement by AST kind and exact text. It
refuses drift before writing. Replaying a fully adapted input leaves the
bytes and modification time alone. The tests read the adapter's own
snapshot refs.

adapter-table-mentions: This adapter does not rely on a tsc table.

At a1ff6640, J-n0rphwc records the unit's first stop at checker.ts:1996:17,
NotYet "an array of any", not remeasured. Expected first stops cleared: 0.
A site census is needed to show the edited assertion's refusal is gone.
The unapplied wrong versions leave or restore the erased assertion.
Compiler accepts the type-only portion. Loom owes the lane whole with
head and control, unit and site census, dead and restored-site checks,
stock JavaScript and declarations, value count, every-head gates, and
wrong versions with a control. The Correctness read and JavaScript
output conditions for 168 belong to a future head that lowers it.
