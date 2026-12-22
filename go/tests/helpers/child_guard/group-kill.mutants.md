# A command's group left alive: mutants (#4hkjc6b)

Run puts its command in a process group of its own and kills the whole group, when its context is cancelled and when
the command stalls. What a kill of the command alone leaves behind holds the output pipe for a minute, then writes that
it outlived it, and the test that reads that line is red. Each mutant below turns its test red.

| Mutant                        | Edit                                                                                           | Patch                                                                               | Red                                        | Run                                                                                                                                      |
| ----------------------------- | ---------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- | ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------- |
| cancel-kills-the-leader-alone | A cancelled context kills the command alone, so what it started lives on and holds its output. | `go/tests/helpers/child_guard/testdata/mutants/cancel-kills-the-leader-alone.patch` | `TestContextCancellationKillsProcessGroup` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestContextCancellationKillsProcessGroup$' ./go/tests/helpers/child_guard/` |
| stall-kills-the-leader-alone  | A stall kills the command alone, so what it started lives on and holds its output.             | `go/tests/helpers/child_guard/testdata/mutants/stall-kills-the-leader-alone.patch`  | `TestKillsProcessGroup`                    | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestKillsProcessGroup$' ./go/tests/helpers/child_guard/`                    |
