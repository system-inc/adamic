# A group signalled after its leader's reap: mutants (#rcmjshy)

Capture kills its command's whole process group. Once the leader is reaped and no member of its group lives, the pid is
free for an unrelated process to take and lead a group of its own, so a kill sent then can reach processes child_guard
never started. `processGroup` signals only while the leader is unreaped: it sees the exit with waitid's `WNOWAIT`,
kills what the leader left, marks the group reaped under the lock ctx's kill takes, then reaps.

The tests run on Linux, where waitid can say it. Their signal asks the kernel, not the group's flag, since waitid on a
reaped child fails with `ECHILD`, and sends nothing once the leader is reaped, so the mutant run itself signals no
reused id. Each mutant below turns its test red.

| Mutant                         | Edit                                                                                    | Patch                                                                                | Red                                                 | Run                                                                                                                                               |
| ------------------------------ | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ | --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| group-signalled-after-the-reap | The group is signalled once more after its leader is reaped, whatever became of its id. | `go/tests/helpers/child_guard/testdata/mutants/group-signalled-after-the-reap.patch` | `TestCaptureSignalsTheGroupOnlyBeforeTheReap`       | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestCaptureSignalsTheGroupOnlyBeforeTheReap$' ./go/tests/helpers/child_guard/`       |
| group-signalled-after-the-reap | The same edit, where the context ended first and its kill came before the reap.         | `go/tests/helpers/child_guard/testdata/mutants/group-signalled-after-the-reap.patch` | `TestCaptureCancelSignalsTheGroupOnlyBeforeTheReap` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestCaptureCancelSignalsTheGroupOnlyBeforeTheReap$' ./go/tests/helpers/child_guard/` |
