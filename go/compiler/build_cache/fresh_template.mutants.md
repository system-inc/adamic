# A failed template takes only its own directory: a mutant (#a4vsqy4)

The identity tests build a Go build cache once, in a directory made for it in the machine's temporary directory, and
remove that when they end. The temporary directory is every program's. Once, a template whose build failed answered
another path than one that worked, and the removal took the whole of it. The mutant does that again, in a temporary
directory of the test's own.

| Mutant         | Edit                                                                                                          | Patch                                                                          | Red                                 | Run                                                                                                                          |
| -------------- | ------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ | ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| parent-removed | What is removed is the directory the made one is in, the machine's temporary directory, and not the made one. | `go/compiler/build_cache/testdata/fresh-template-mutants/parent-removed.patch` | `TestAFailedTemplateIsRemovedAlone` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAFailedTemplateIsRemovedAlone$' ./go/compiler/build_cache/` |
