# The merge step names a hang

The delta fails a program that never finishes where Node does (#8hmv3q9), and the step says both times.

| Mutant      | Edit                                                                       | Patch                                                               | Red                            | Run                                                                                                                                |
| ----------- | -------------------------------------------------------------------------- | ------------------------------------------------------------------- | ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- |
| hang-unread | The step judges a hang as any other disagreement, so neither time is said. | `go/command/steward/admission_delta/mutants/hang/hang-unread.patch` | `TestAdmissionDeltaNamesAHang` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAdmissionDeltaNamesAHang$' ./go/command/steward/admission_delta/` |
