# Family 2 readonly concatenate inputs

Compiler authorized this head on #bbssdcy, Nov 30 2026 at 11:48:49Z.
The three refusal-scan sites are in createTypeChecker in checker.ts.
The probes cleared all three with no replacement stop. No site was
left out. The site and unit censuses are owed on the build machines.

| Applied site | Readonly local                                          |
| ------------ | ------------------------------------------------------- |
| 14227:68     | restParams in expandSignatureParametersWithTupleMembers |
| 49764:63     | semanticDiagnostics in getDiagnosticsWorker, deferred   |
| 49770:62     | semanticDiagnostics in getDiagnosticsWorker, current    |

The map in core.ts writes its fresh result with one push. The local
restParams supplies that array to concatenate and has no writer.
The diagnostic collection owns writes through add in utilities.ts.
Its insertSorted call reaches the empty-array push, replacement
splice, or insertion splice in core.ts. The fourth duplicate splice
requires allowDuplicates, which this call omits. No writer goes
through semanticDiagnostics.

getDiagnosticsWorker already returns readonly Diagnostic[]. Its
one caller, getDiagnostics, returns the same readonly type. The
global diagnostic path uses copy-on-write after a read. The checker
API's global array is sliced by program.ts before sorting. The
semantic consumer in program.ts merges via flatten, whose result is
fresh. The services code fixes only read checker diagnostics.

Both locals select concatenate's existing readonly overload. Its
mutable overload remains available. It can return an input by
identity when the other is empty, and completions pushes into a
result from the mutable overload. See 99-readonly-family3-views-3.

The edits are local type annotations. No public declaration changes,
and TypeScript 6.0.3 emits byte-identical JavaScript for checker.ts.
