# Relative-path mutants

relative (go/command/adamic/main.go) shortens only a text that starts with the working directory, so a lowering error's
`adamic: ` prefix goes outside the call, or the absolute path is printed (#vr4g8tk). The pin runs `adamic c` on a
refused file from its own directory, and the guard reads every call of relative in the package.

| Mutant | Edit                                                                                                                           | Patch                                                                          | Red                                      | Run                                                                                                                         |
| ------ | ------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------ | ---------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| A      | compileLibrary shortens `"adamic: "+lowerWithOptionsError.Error()` again, so the refusal names refused.a by its absolute path. | `go/command/adamic/mutants/relative-paths/compile-library-prefix-inside.patch` | `TestLoweringRefusalNamesTheFileAsTyped` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestLoweringRefusalNamesTheFileAsTyped$' ./go/command/adamic/` |
| B      | worker's build error is shortened with its prefix inside, a road no test runs through the command.                             | `go/command/adamic/mutants/relative-paths/worker-prefix-inside.patch`          | `TestRelativeIsNeverHandedAPrefixedText` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestRelativeIsNeverHandedAPrefixedText$' ./go/command/adamic/` |
