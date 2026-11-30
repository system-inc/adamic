# checkSentinelWrites' mutants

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
