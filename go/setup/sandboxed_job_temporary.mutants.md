# Temporary directory mutants

A caller of go/setup/sandboxed-job.sh may name the temporary directory its command gets, so it can remove it when the
command ends, as verify's Mutants step does for each row (#371rbjv). The name is the shell's alone: a row may run this
script's own tests, whose shells must not take the row's directory for theirs.

| Mutant                   | Edit                                                                            | Patch                                                                          | Red                                                    | Run                                                                                                                              |
| ------------------------ | ------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ | ------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------- |
| callers-directory-unread | The caller's name is unread, so every command gets the scratch's one directory. | `go/setup/testdata/temporary-directory-mutants/callers-directory-unread.patch` | `TestSandboxedJobGivesTheScratchItsTemporaryDirectory` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestSandboxedJobGivesTheScratchItsTemporaryDirectory$' ./go/setup/` |
| name-passed-on           | The name reaches every program the shell starts.                                | `go/setup/testdata/temporary-directory-mutants/name-passed-on.patch`           | `TestSandboxedJobGivesTheScratchItsTemporaryDirectory` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestSandboxedJobGivesTheScratchItsTemporaryDirectory$' ./go/setup/` |

Read again.
