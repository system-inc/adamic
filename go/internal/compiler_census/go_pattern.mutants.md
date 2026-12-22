# Go patterns that walk folders: mutants

A unit's key doesn't move when a package is added below one its tests have go build or list, since go was given each
package by name (#wpfk7e4). One test holds every package outside go/command/steward to that. The mutant below turns it
red.

| Mutant                           | Edit                                                                                                                                            | Patch                                                                                 | Red                                        | Run                                                                                                                                     |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- | ------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------- |
| helper-lists-every-package-below | A helper hands go a folder and every package below it, through a function it's given, so a package added there changes a test and moves no key. | `go/internal/compiler_census/testdata/mutants/helper-lists-every-package-below.patch` | `TestEveryPatternThatWalksFoldersIsListed` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestEveryPatternThatWalksFoldersIsListed$' ./go/internal/compiler_census/` |
