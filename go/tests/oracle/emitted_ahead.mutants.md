# A shard's programs are emitted beside each other: mutants (#09jw91a)

A count shard is keyed by the C of its programs, so each is emitted before anything is looked up. They are emitted 16 at
a time and handed to the test that counts them, each once. The test emits programs alone and beside each other, in two
orders, and holds each to the same C.

| Mutant                            | Edit                                                                                          | Patch                                                                                    | Red                                       | Run                                                                                                                        |
| --------------------------------- | --------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| programs-under-one-anothers-paths | A worker puts its program's C under another program's path.                                   | `go/tests/oracle/testdata/emitted-ahead-mutants/programs-under-one-anothers-paths.patch` | `TestAProgramEmittedAheadIsWhatItIsAlone` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAProgramEmittedAheadIsWhatItIsAlone$' ./go/tests/oracle/` |
| kept-after-it-is-taken            | What was emitted ahead stays after a test has taken it, so a second reading is never emitted. | `go/tests/oracle/testdata/emitted-ahead-mutants/kept-after-it-is-taken.patch`            | `TestAProgramEmittedAheadIsWhatItIsAlone` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAProgramEmittedAheadIsWhatItIsAlone$' ./go/tests/oracle/` |
