# Mutants step mutants

verify's Mutants step holds a mutant only when its run says its named test's own failure, which it reads in all of the
run's output that was kept (#mytpbkm). The mutant below turns its test red.

| Mutant                | Edit                                                                                          | Patch                                                                     | Red                                    | Run                                                                                                                                |
| --------------------- | --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- | -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| last-lines-read-alone | Only a run's last 30 lines are read, so a test that logs more reads as no failure of its own. | `go/command/steward/mutants/testdata/mutants/last-lines-read-alone.patch` | `TestMutantsReadsATestsOwnFailureLine` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestMutantsReadsATestsOwnFailureLine$' ./go/command/steward/mutants/` |
