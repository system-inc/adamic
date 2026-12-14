# Missing-tool mutants

A native build asks for every tool it runs before it compiles, and names a missing one with how to install it, exit 1,
where the lookup's own error said only what failed (missing_tool_error.go, #ysw65t2): clang, the archiver, and lld on a Linux build
that links with it.

| Mutant              | Edit                                                                               | Patch                                                               | Red                                           | Run                                                                                                                              |
| ------------------- | ---------------------------------------------------------------------------------- | ------------------------------------------------------------------- | --------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| lld-never-looked-up | lld is never asked for, so a Linux build without it reaches clang's link.          | `go/command/adamic/mutants/missing-tools/lld-never-looked-up.patch` | `TestABuildNamesTheToolItCantFind`            | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestABuildNamesTheToolItCantFind$' ./go/command/adamic/`            |
| check-never-called  | adamic build never asks for its tools, so a machine without clang compiles anyway. | `go/command/adamic/mutants/missing-tools/check-never-called.patch`  | `TestBuildWithNoClangExitsOneBeforeCompiling` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestBuildWithNoClangExitsOneBeforeCompiling$' ./go/command/adamic/` |
