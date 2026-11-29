# Rule 3300 relation-view proofs

Run `prove.sh fixtures`, `prove.sh assumptions`, `prove.sh latent`, and
`prove.sh gates` with the repository's Go toolchain and pinned submodules.
The fixture uses the same return-slot relation as the production oracle's
`relation_views/return.ts`. The test overlay observes the unit's installed
and taken maps just before the scoped tail. The fixture also checks the
census stream for findings and confirms the scoped tail ran. The main
comparison substitutes the pinned main's first-error driver. The mutant
removes only the install.

The gate commands run locally. Loom still needs both paired tsc census
passes. Check that only units with recorded relation-view sites change,
that no unit newly stops, and that the next stop is visible for the five
sites in #zkp356b (moduleNameResolver.ts:130 and :2435, symbolWalker.ts:104,
utilities.ts:11072 and :2014).

## Workspace results

- PASS Main runs the fixture without a finding, and the observer confirms
  that the unit has no installed view.
- FAIL Main emits the brief's literal “which no relation view checks”
  diagnostic. The fixture reaches its return without that finding.
- PASS Head takes the recorded view at the return, with no finding.
- PASS Skipping the install fails `TestLatentTakesRecordedRelationView`
  with `admit: no relation view installed` from the observer.
- PASS The two-unit fixture leaves the sibling's view untaken in each
  unit. Both scoped tails run without a finding.
- PASS The scoped-tail and shared-checker guards each reject their
  targeted mutation.
- PASS `latent-whole`, including statecopy, overlaytext, refusalrewrite,
  and the pass-ledger guard.
- PASS The diff matcher fires only `every-head`. Local checks pass for
  `format`, `touched-packages-whole`, `compilercensus`, and
  `parallelcensus`.
- FAIL The entry and compiler-directory tsc pairs are pending on Loom.

## Cast follow-up

The reduced `utilities.ts` cast runs with zero checker diagnostics.

```ts
interface Type { readonly flags: number; }
interface TypeParameter extends Type { readonly isThisType?: boolean; }

export function isThisTypeParameter(type: Type): boolean {
    return !!(type.flags & 1 && (type as TypeParameter).isThisType);
}
```

Pinned main emits this exact text at the cast (path normalized to
`optional.ts`). The refusal scan and lowering each emit it.

```text
optional.ts:5:34: Adamic 0.1 refuses an unproven relation from Type to TypeParameter: optional field isThisType has no proven compatible presence/type; keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening); use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)
```

- PASS The pinned main driver emits the cast finding.
- FAIL The head clears the finding. The head and skip-install variant
  both emit the same two findings as pinned main.
- FAIL The skip-install variant brings back a finding cleared by the
  head. There is no difference to pin.

The three runs used the same production compiler sources. Rule 1900
(`castRefusal`) stops this operand-to-target relation before rule 3300.
Even if rule 3300 reaches this shape, `optionalAtSite` supplies no
recordable site for the operand-to-target relation. During lowering,
`castValue` runs `castProof` before `relationViewValue` can apply a view.
Adding a required member to `TypeParameter` made the cast take the
structural downcast road with no finding in all three runs. Putting
`type as Type` in a return slot declared as `TypeParameter` also had no
finding in all three runs. That is the outgoing-slot relation that
rule 3300 can record on an `as` expression.

The original return-slot fixture remains the observer pin. Main lowers
its value plain. Head takes the recorded view, so that unit can show
findings from production's view registration for the first time.

## Cast proof on the re-cut base

Main `8ba0d981c865e627b08780db05ee9bc79934bc02` contains Emit's
cast road from `540042f6`. The cast pin on
`fc6a7b68158afa99c5a44f753c67d3f30c5020c7` uses the reduction above with
a `constraint?: Type` member before `isThisType`, as in Emit's
`optional_cast_fallthrough/flags.ts`. Run `prove-cast.sh` from the cast-pin
checkout. The script uses main's exact first-error driver in the same
overlay as the head test and the skip-install mutant.

- PASS Main reports a lowering finding at `optional-cast.ts:5:34`.
- PASS The head attempts the unit and emits no finding.
- PASS The skip-install mutant restores main's finding and fails
  `TestLatentOptionalCastTakesScannedRelationView`.
- PASS `go test -count=1 ./stage3/census/latent/...` on the head.

Main's exact finding reason, also emitted by the mutant:

```text
a cast from Type to TypeParameter whose only failure is an optional field the source lacks, which no relation view checks: constraint
```
