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
