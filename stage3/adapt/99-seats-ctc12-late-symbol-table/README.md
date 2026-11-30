# Family 188 late-symbol table

Compiler assigned family 188 on #bbssdcy on Nov 30, 2026 at 07:52:13Z.
Diagnostics reopened its self-accept road on #bbssdcy at 13:4xZ
after NoInfer lowering landed as 809a6147. This cut builds the one
refusal-scan site at `src/compiler/checker.ts:13975:33`. Zero
lowering-phase sites are in scope. There are no remaining sites in
this head's scope.

The stock cast from `SymbolTable` to `Map<__String, TransientSymbol>`
stops because the wider map can write Symbol where TransientSymbol
is read. The local now calls `createSymbolTable<TransientSymbol>()`
to allocate that exact empty map. The @internal producer takes
`readonly NoInfer<S>[]` as its optional input and defaults S to
Symbol. Stock TypeScript resolves S to Symbol at all 68 other
calls. Their result is mutually assignable with SymbolTable.

The producer inserts the optional inputs in its existing loop and
has one return, `return result;`. Both direct late-map writes supply
TransientSymbol, at checker.ts:13908:34 and :13948:13. The two writes
through the combined result are at :14020:40 and :14022:30. They use
its existing SymbolTable view. The family 2 argument to
`combineSymbolTables` at :14009:62 has the same
`Map<__String, TransientSymbol>` type and contextual type.

The planner pins the local statement and the full @internal
producer by AST and text, including its sole return. It refuses
drift or a second application before writing. The change is
type-only. Stock TypeScript 6.0.3 emits byte-identical JavaScript
for checker.ts and utilities.ts. The full census and published
declaration comparison are owed to the build machines.
