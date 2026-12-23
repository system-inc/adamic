# The merge step names a memory error

The delta fails a program for a memory error in its native run (#3f6q7nm), and the step charges the change by that name.

| Mutant        | Edit                                                                                                           | Patch                                                                         | Red                                   | Run                                                                                                                                       |
| ------------- | -------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- | ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| memory-unread | The step judges a program failed for a memory error by its agreement alone, so it reads as agreeing with Node. | `go/command/steward/admission_delta/mutants/memory-error/memory-unread.patch` | `TestAdmissionDeltaNamesAMemoryError` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAdmissionDeltaNamesAMemoryError$' ./go/command/steward/admission_delta/` |
