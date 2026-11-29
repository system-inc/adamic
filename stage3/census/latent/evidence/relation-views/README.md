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
