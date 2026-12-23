# A program a test writes is never found busy: a mutant (#2gkbw83)

The check in written_programs_test.go names every program a test writes without the fork lock. A file no change can touch
yet is excused by its path, and the excuse is named once the file needs none.

| Mutant                   | Edit                                                                                  | Patch                                                                                                     | Red                                                  | Run                                                                                                                                                          |
| ------------------------ | ------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| excuse-outlives-its-need | A file in cantChangeYet that writes no program another way any more keeps its excuse. | `go/command/adamic_gate/parallel_census/testdata/written-programs-mutants/excuse-outlives-its-need.patch` | `TestAFileThatCantChangeIsExcusedOnlyWhileItNeedsIt` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAFileThatCantChangeIsExcusedOnlyWhileItNeedsIt$' ./go/command/adamic_gate/parallel_census/` |
