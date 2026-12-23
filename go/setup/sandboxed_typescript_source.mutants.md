# TypeScript source mutants

sandboxed_typescript_source gives a job its own copy of the image's TypeScript source, once: a whole copy the job made is
used again, one cut off halfway never is, and one the job didn't make is refused (#akx2m2h).

The first two rows ask for the source themselves before their test. A merge's Mutants step runs the rows in one job, each
in a shell of its own, so the second passes only when it can use the copy the first made. The third's fault is refusing
such a copy, so it doesn't ask.

| Mutant               | Edit                                                                                             | Patch                                                                    | Red                                                        | Run                                                                                                                                                                 |
| -------------------- | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------ | ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| half-copy-taken      | The copy is made in its own place and marked before it's filled, so one cut off halfway is used. | `go/setup/testdata/typescript-source-mutants/half-copy-taken.patch`      | `TestSandboxedTypescriptSourceNeverUsesAHalfCopy`          | `source go/setup/sandboxed-job.sh && sandboxed_typescript_source && go test -count=1 -run '^TestSandboxedTypescriptSourceNeverUsesAHalfCopy$' ./go/setup/`          |
| strangers-copy-taken | The mark is unread, so any directory at the copy's place is used.                                | `go/setup/testdata/typescript-source-mutants/strangers-copy-taken.patch` | `TestSandboxedTypescriptSourceRefusesACopyThatIsntTheJobs` | `source go/setup/sandboxed-job.sh && sandboxed_typescript_source && go test -count=1 -run '^TestSandboxedTypescriptSourceRefusesACopyThatIsntTheJobs$' ./go/setup/` |
| whole-copy-refused   | Any copy already there is refused, so the second command of a job that needs the source stops.   | `go/setup/testdata/typescript-source-mutants/whole-copy-refused.patch`   | `TestSandboxedTypescriptSourceIsCopiedOnceAJob`            | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestSandboxedTypescriptSourceIsCopiedOnceAJob$' ./go/setup/`                                           |
