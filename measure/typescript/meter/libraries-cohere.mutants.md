# Mutants for the libraries/cohere move in the meter's harness

The move respells two harness files: `measure/typescript/meter/compiler_test.py` (the probe writes `libraries/cohere/.gitmodules`
and `libraries/cohere/TypeScript`) and `measure/typescript/meter/twice-daily.sh` (per-ref mode's `insteadOf` paths under
`libraries/cohere`). Each was undone alone against the head and the meter's compiler test run (Loom jobs J-c8zegc9 and
J-nkbvm2k, Dec 7).

- The probe put back at `cohere/`: red. `test_explicit_pin_uses_requested_commit` and
  `test_legacy_latent_mode_and_stale_full_claim` fail with "cannot read cohere's TypeScript submodule path from
  .../libraries/cohere/.gitmodules", since the cloud reader the probe copies reads the moved path. Restored: green.
- The `insteadOf` paths put back at `cohere/`: still green. No test reaches per-ref mode's submodule update, so that
  respelling is held only by the meter's own runs on a box, not by a test.
