# A program found busy when it is run: mutants (#2gkbw83)

`WriteProgram` holds Go's fork lock for reading from the open to the close, so no child of this process is started
while the program is open for writing. A child that was would hold it open until it execs, and Linux refuses to run a
file anything has open for writing. The test writes a program and runs it 200 times while eight loops start children,
and the mutant below turns it red with "text file busy".

| Mutant                           | Edit                                                                                                       | Patch                                                                                  | Red                                         | Run                                                                                                                                       |
| -------------------------------- | ---------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| program-written-without-the-lock | The fork lock is let go before the write, so a child can be started while the program is open for writing. | `go/tests/helpers/child_guard/testdata/mutants/program-written-without-the-lock.patch` | `TestAWrittenProgramRunsWhileChildrenStart` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAWrittenProgramRunsWhileChildrenStart$' ./go/tests/helpers/child_guard/` |
