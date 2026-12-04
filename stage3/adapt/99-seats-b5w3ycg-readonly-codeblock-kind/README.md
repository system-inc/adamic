# Readonly CodeBlock.kind

Compiler's Nov 16 2026 16:37:52Z ruling on #b5w3ycg permits readonly
`kind` on each CodeBlock member. Diagnostics applied that ruling to
families 38 and 104 on Nov 29 2026 14:50:59Z in the same thread.

`ExceptionBlock`, `LabeledBlock`, `SwitchBlock`, `LoopBlock`, and
`WithBlock` are private to `src/compiler/transformers/generators.ts`.
The checker found eight object literal initializers and zero writes to
their `kind` after construction. None of the interfaces or CodeBlock
appears in the published TypeScript 6.0.3 `typescript.d.ts`.

All seven sites use the readonly union. The positions below are in
`generators.ts` in the fully applied base at 6929ed40.

| Family | Position | Function          | Expression                      |
| ------ | -------- | ----------------- | ------------------------------- |
| 38     | 2200:23  | endWithBlock      | `endBlock() as WithBlock`       |
| 38     | 2287:27  | endExceptionBlock | `endBlock() as ExceptionBlock`  |
| 38     | 2341:23  | endLoopBlock      | `endBlock() as LoopBlock`       |
| 38     | 2380:23  | endSwitchBlock    | `endBlock() as SwitchBlock`     |
| 38     | 2408:23  | endLabeledBlock   | `endBlock() as LabeledBlock`    |
| 104    | 2248:27  | beginCatchBlock   | `peekBlock() as ExceptionBlock` |
| 104    | 2270:27  | beginFinallyBlock | `peekBlock() as ExceptionBlock` |

In upstream `generators.ts:2341`, `endLoopBlock` asserts
`Debug.assert(peekBlockKind() === CodeBlockKind.Loop);`. Its cast at
upstream line 2342 changes from `endBlock() as SwitchBlock` to
`endBlock() as LoopBlock`. All seven targets match the member checked
by their preceding assertion. The eight callers, at upstream v6.0.3
call lines in `generators.ts`, are:

- 1458 `transformAndEmitDoStatement`
- 1469 `visitDoStatement`
- 1499 `transformAndEmitWhileStatement`
- 1510 `visitWhileStatement`
- 1577 `transformAndEmitForStatement`
- 1611 `visitForStatement`
- 1698 `transformAndEmitForInStatement`
- 1736 `visitForInStatement`

Diagnostics authorized this one retarget on #b5w3ycg on Nov 29 2026
at 15:46:52Z. Compiler accepts the head under the split once its gates
are green.

Zero sites were left with the writable-kind stop. Diagnostics accepted
the exposed NotYet at `generators.ts:2257:9`, the checked field write
`exception.catchVariable = name;` in `beginCatchBlock`. The write
guard describes this as "writing a checked object field that may hold
undefined or null, whose checked write can't change the representation
its slot holds". This is the separate Compiler follow-up. The site
census on the build machines will verify the exposure.

The adapter makes five readonly property signature edits and one cast
retarget. This is a type-only adaptation. Stock TypeScript 6.0.3 emits
identical JavaScript for the touched file.
