# A capture that ends with a line still in its pipe: a mutant (#9pcte8b)

A command's line is in the pipe as soon as it is written, and in what Capture returns once a reader has taken it out. On
a busy machine the capture's context can end between the two. The capture then stops its readers, takes what each pipe
holds, and only then closes them.

| Mutant                           | Edit                                                                                         | Patch                                                                                  | Red                                                   | Run                                                                                                                                                 |
| -------------------------------- | -------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ----------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| capture-ended-with-lines-waiting | What a pipe holds when the context ends is left in it, though it was written before the end. | `go/tests/helpers/child_guard/testdata/mutants/capture-ended-with-lines-waiting.patch` | `TestAnEndedCaptureKeepsTheLineItsReaderHadntReached` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAnEndedCaptureKeepsTheLineItsReaderHadntReached$' ./go/tests/helpers/child_guard/` |
