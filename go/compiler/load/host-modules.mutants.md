# Mutants for the adamic: namespace's homes (#0t7w29t)

Each host declaration lives in one adamic: module, and lowering recognizes a host function by its name
and the prelude that declares it, never by the module (`isPreludeFunction`). So a declaration in the
wrong module still lowers as itself, and only the resolution pins in `host_modules_test.go` hold where
it lives.

The first row moves Utf8's declarations into Json's block, which every program importing them also
catches. The second is the one only the pin catches: Json's block exports them as well, so every program
still loads, and only the half that imports each declaration from a module that isn't its home sees
`adamic:serialization/Json` answer for `utf8ByteLength`. The third holds lowering's half of the Workers home: it
compares the declaring module with the old name, so a Kv call through the real home is no capability.

| Mutant                                          | Patch                                                    | Red                                               | Run                                                                                                                                                                                                               |
| ----------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Utf8's declarations move into Json's block      | `go/compiler/load/mutants/host-module-wrong-home.patch`  | `TestEveryHostDeclarationResolvesFromItsHomeOnly` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/compiler/load/ -count=1 -run '^TestEveryHostDeclarationResolvesFromItsHomeOnly$'` |
| Json's block also exports Utf8's declarations   | `go/compiler/load/mutants/host-module-second-home.patch` | `TestEveryHostDeclarationResolvesFromItsHomeOnly` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/compiler/load/ -count=1 -run '^TestEveryHostDeclarationResolvesFromItsHomeOnly$'` |
| Lowering reads the Workers home by its old name | `go/compiler/load/mutants/workers-member-old-home.patch` | `TestKvMemberIsRecognizedOnlyFromTheWorkersHome`  | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/compiler/lower/ -count=1 -run '^TestKvMemberIsRecognizedOnlyFromTheWorkersHome$'` |
