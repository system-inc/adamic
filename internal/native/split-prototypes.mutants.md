# One prototype per emitted function name mutants (#88qe5d7)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/native/split-prototypes.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

Both rows are one edit, the prototype loop in `cProgram` (emit.go) written one prototype per IR function again, as it was
before: a library string helper called at two call sites (charAt, substring, substr, raw, lastIndexOf with a position) is
two IR functions under one C name, so the C holds the name's prototype twice and its body once, and a split build reads
each static prototype as a definition and refuses the second (`native: split: duplicate definition`).

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. One prototype per IR function, the names counted | `internal/native/mutants/split-one-prototype-per-function.patch` | `TestLibraryHelpersCalledTwiceAreOnePrototypeAndOneBodyPerName` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/native; go test ./internal/native/ -count=1 -run '^TestLibraryHelpersCalledTwiceAreOnePrototypeAndOneBodyPerName$'` | The `continue` after a repeated name's check removed, so a repeated name writes its prototype again. | Each helper's name has two prototypes and one body, and splitC refuses the program as a duplicate definition. |
| B. One prototype per IR function, the split build | `internal/native/mutants/split-one-prototype-per-function.patch` | `TestSplitBuildOfLibraryHelpersCalledTwicePrintsWhatNodePrints` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/native; go test ./internal/native/ -count=1 -run '^TestSplitBuildOfLibraryHelpersCalledTwicePrintsWhatNodePrints$'` | The same edit. | Build fails with `native: split: duplicate definition adamic_function_library_string_charAt_<key>`. |
