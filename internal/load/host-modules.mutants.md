# Mutants for the adamic: namespace's homes (#0t7w29t)

Each host declaration lives in one adamic: module (Adamic on #za5680j), and lowering recognizes a host function by its
name and the prelude that declares it, never by the module (internal/lower/prelude.go, isPreludeFunction). So a
declaration in the wrong module still lowers as itself, and only the resolution pins in `internal/load/host_modules_test.go`
hold where it lives. `TestEveryHostDeclarationResolvesFromItsHomeOnly` imports each declaration from its home, which
must load, and from every other module, which must be TS2305 or TS2724, from a table written in the test rather than
read from the prelude.

Row 1 is the mutant the head was asked for: Utf8's declarations moved into Json's block. Every program that imports
`utf8Length` or `utf8At` from `'adamic:text/Utf8'` stops loading too, so it is caught widely. Row 2 is the one only the
pin catches: Json's block exports Utf8's declarations as well, so every program still loads and lowers, and only the
half that imports each declaration from a module that isn't its home sees `'adamic:encoding/Json'` answer for
`utf8Length`.

| Mutant | Patch | Red | Run |
| --- | --- | --- | --- |
| Utf8's declarations moved into Json's block | `internal/load/mutants/host-module-wrong-home.patch` | `TestEveryHostDeclarationResolvesFromItsHomeOnly` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/load; go test ./internal/load/ -count=1 -run '^TestEveryHostDeclarationResolvesFromItsHomeOnly$'` |
| Json's block also exports Utf8's declarations | `internal/load/mutants/host-module-second-home.patch` | `TestEveryHostDeclarationResolvesFromItsHomeOnly` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/load; go test ./internal/load/ -count=1 -run '^TestEveryHostDeclarationResolvesFromItsHomeOnly$'` |
| A source imports the retired 'adamic' again | `internal/load/mutants/retired-import-in-a-source.patch` | `TestNoProgramSourceImportsARetiredModule` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/load; go test ./internal/load/ -count=1 -run '^TestNoProgramSourceImportsARetiredModule$'` |
| Lowering reads the Workers home by its old name | `internal/load/mutants/workers-member-old-home.patch` | `TestKvMemberIsRecognizedOnlyFromTheWorkersHome` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestKvMemberIsRecognizedOnlyFromTheWorkersHome$'` |

Row 3 holds the done-when: `internal/oracle/testdata/arguments.a` imports `programArguments` from `'adamic'` again, and
`TestNoProgramSourceImportsARetiredModule`, the walk of every tracked source, names it. Row 4 holds lowering's half of the
Workers home (Lower's condition): `internal/lower/library_workers.go` compares the declaring module's name with
`'adamic/workers'` instead of `load.WorkersModule`, so a Kv call through the real home is no capability, and
`TestKvMemberIsRecognizedOnlyFromTheWorkersHome` sees `workersMemberName` answer `""` for it.
