# checkSentinelWrites' mutants

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/sentinel_writes.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The pass call dropped | `internal/lower/mutants/sentinel-writes-pass-dropped.patch` | `TestSentinelWriteRefused` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestSentinelWriteRefused$'` | Take the checkSentinelWrites block out of lowerWithElementKey, so every obligation is admitted with nothing judging it. | A push through one view of the shared array lowers, where the head refuses it. |
| B. The pass call dropped, library writes | `internal/lower/mutants/sentinel-writes-pass-dropped.patch` | `TestSentinelLibraryWritesRefused` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestSentinelLibraryWritesRefused$'` | The same edit as A. | unshift and copyWithin, which write only through their library helpers' own array writes, lower where the head refuses them. |
| C. A writer the switch forgets | `internal/lower/mutants/sentinel-write-receiver-push-unnamed.patch` | `TestSentinelWriteReceiverNamesEveryArrayWriter` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestSentinelWriteReceiverNamesEveryArrayWriter$'` | Drop ir.ArrayPush's case from sentinelWriteReceiver, so a push reads as no write. | The source test names ir.ArrayPush as an array holder the switch doesn't name and no reader entry lists. |

The runs below were the evidence before the table, kept for their job ids.

**The pass call taken out of `lowerWithElementKey`** (the `if err := lowering.checkSentinelWrites()` block in
lower.go), every obligation then admitted with nothing judging it:

- `TestSentinelWriteRefused` and `TestSentinelEntryReturnRefused` go red with "want sentinel refusal, got
  <nil>" (Loom job J-k8hb8m2 at 7711057a; J-h61hxt6 at 1f8c2903).
- `TestSentinelSharedFieldWriteRefused`'s program, lowered and run natively under the sanitizers with the pass
  taken out, reads the number pushed through `Counted[]` as the string `Named[]` expects: AddressSanitizer
  reports a SEGV on a read (J-h61hxt6, its probe test lowering through `lowersAndAgreesWithNodeAs` and
  `accessorReachNative`; Node prints `undefined`). At the head the program is refused at the view.
- The AuditSymbol program reading `symbols[0].symbol` after a push of `{ type: 7 }` stops natively at exit 70,
  on #8nj5pn4's field-presence check, where Node prints `undefined` (J-1mtqdsa): loud, so the shared-field
  program is the one that shows the silent misread.
- `TestSentinelLibraryWritesRefused`'s unshift and copyWithin rows, which write the shared array only through
  their library helpers' own array writes, lower with the pass taken out and go red with "want sentinel refusal,
  got <nil>"; its shift row, which pins shift's own earlier stop, stays green (Loom job J-zx67gwt at afc494fb).

**`sentinelWriteReceiver`'s list falling behind the IR**: `TestSentinelWriteReceiverNamesEveryArrayWriter` reads
every `internal/ir` node with an `Array Expression` field and fails on one the switch doesn't name and
`sentinelArrayReaders` doesn't list. Its first run went red on two real holders the list had missed,
`ArrayOfScalars` and `JoinEnter`, both readers now named (J-tzsyewj at 00572bbb).
