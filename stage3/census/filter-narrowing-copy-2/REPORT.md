# Filter narrowing copy evidence

Pinned main is 4ae0bcb3feb98f128baef7474c1348dc10c7f803. The previous reports at b43f88d7647a3da572951b4a5a990125f1f38648 were read before preparing this run. Git advertises that revision under refs/archive/typescript/filter-narrowing-copy-evidence.

The unchanged prior null-containing fixture completed against the pinned lowerer. The full-mode stream reports no checker diagnostics, no lowering findings, and concrete instantiation witnesses for both helpers. The tool uses a fixed measurement label even when checker_rejected is false. The three paired file runs are still separate obligations.

The stock checker census visited 714 roots and found 157 original filter calls.
The scratch candidate moved 5 calls from overload 1 and 11 from overload 5.
The other 141 retained their exact declaration text. The two stock builds
produced matching bundled declarations. The alias-restoring mutation failed
freshResultWhenEveryElementPasses. The gate selector and startup failures are
in gates-attempt. The standalone compilercensus and parallelcensus suites passed.

## Stop on the actual JSON conversion call

The scratch candidate used the stock checker's current 16-call inventory.
The trial removed signatures 1 and 5. It put the relevant edits in
axolotl-j, core-multimap, receiver-transformers and method-value-views,
with the remaining owner pins in the new adapter. That local trial was
`770908403ecf308d7a81916478856493b984fd89`. Its branch was deleted after the
stop. Only the evidence branch was pushed.

The full checker-clean command-line census enters `filterNarrowed` through
`convertArrayLiteralExpressionToJson` and stops at `f(value)` in
`core.ts:303:13`:

> a checked predicate target whose base has no required field to check (AdamicJsonRecoveryObject)

`AdamicJsonRecoveryValue` includes this string-indexed object. The adapter's
predicate excludes undefined and retains the object member. The null-containing
reduced control did instantiate both helpers and remains a pass for that
control. The actual caller exposes the next prerequisite at the predicate call.

The filter-overload refusal disappears from both JSON conversion records.
The nested conversion's first stop becomes the predicate-target refusal.
The outer `convertToJson` unit first reports the existing fixed-object/record
storage conversion in both trees, and later reaches the new predicate stop.
The completed core pair has 16 findings on each side. The completed command-line
pair has 287 before and 283 after. `first-stops.tsv` lists the first reported
finding per unit for the completed pairs. The raw streams preserve all later
findings. The factory pair was cancelled before completion.

The observer's positive control detected strict equality, strict inequality,
Map and Set key operations, and a VM comparison. The full baseline oracle was
cancelled after the lowering stop and logged a hook timeout before interruption.
Its partial counts cannot establish the identity premise. The copying oracle
did not start. The adapted-tree Go product and head apply were also cancelled,
and the full Go lane suite did not start. `cancelled.txt` records the signals.

The baseline stock checker moved four calls from original overload 2 to
original overload 4 relative to the archived November 17 census. This trial's
before/after check holds all six retained overloads to the pinned main's
resolved signatures.

Run `python3 results.py` for the seven proof lines. FAIL includes incomplete
checks after the mandatory stop. The only observed implementation failure is
the predicate lowering stop described above.
