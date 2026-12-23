# Apple binding contents in the lowering key

A program is lowered against the Apple bindings a folder holds, so the lowering key holds each file of that folder by its
path and what it says. The mutant below turns its test red.

| Mutant                     | Edit                                                                                                       | Patch                                                                   | Red                                                | Run                                                                                                                                     |
| -------------------------- | ---------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- | -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| apple-binding-files-unheld | No binding file gets its flag, so a program lowered against other bindings at the same path keeps its key. | `go/internal/lowered/testdata/mutants/apple-binding-files-unheld.patch` | `TestAppleBindingsContentsAtTheSamePathMoveTheKey` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAppleBindingsContentsAtTheSamePathMoveTheKey$' ./go/internal/lowered/` |
