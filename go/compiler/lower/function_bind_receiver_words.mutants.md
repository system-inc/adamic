# Mutant for the bind receiver's words (#d6jncyx)

## M1: the old words

In `go/compiler/lower/lowering_function_bind.go`, the stop under `!lowering.stableBindReceiver(receiver)` says "method bind with an assigned receiver identifier" again.

Expected: `TestBindReceiverWordsNameWhatTheReceiverIs` goes red on both rows, and go/tests/oracle's `TestMethodBindRefusals/assigned_receiver` goes red too.
