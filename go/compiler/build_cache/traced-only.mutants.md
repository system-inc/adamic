# A setting that only builds under a trace, misspelled: a mutant (#j6mtrtp)

`ADAMIC_BUILD_TRACED_ONLY=on` refuses to build a product outside a trace. A misspelled value would turn that off with no
word said, so any value but `on` or none is refused by name.

| Mutant                   | Edit                                                                                         | Patch                                                                                 | Red                                  | Run                                                                                                                           |
| ------------------------ | -------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- | ------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------- |
| misspelled-read-as-unset | A value that is neither on nor empty is read as unset, so untraced builds go through unsaid. | `go/compiler/build_cache/testdata/traced-only-mutants/misspelled-read-as-unset.patch` | `TestAMisspelledTracedOnlyIsRefused` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAMisspelledTracedOnlyIsRefused$' ./go/compiler/build_cache/` |
