# Mutant for File's receiver (#0t7w29t)

A call of a member of `File`, from `adamic:file-system/File`, lowers to a host intrinsic only when the
receiver is `File` itself (`hostFileCall`, lowering_host_file.go). The mutant recognizes it the way the
other host members were first written, by where the member was declared. A program's own value of
`typeof File` has members the prelude declares too, so the mutant reads the disk where the program's
function had to answer: a silent miscompile, and only the pin catches it.

| Mutant                                    | Patch                                                      | Red                                 | Run                                                                                                                                                                                                |
| ----------------------------------------- | ---------------------------------------------------------- | ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A member is recognized by its declaration | `go/compiler/lower/mutants/host-file-by-declaration.patch` | `TestFileIsRecognizedByItsReceiver` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/tests/oracle/ -count=1 -run '^TestFileIsRecognizedByItsReceiver$'` |
