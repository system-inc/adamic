# Family 2 index declarations

Compiler approved the fresh producer's exact declaration-array element
type on #bbssdcy, Nov 30 2026 11:48:49Z. A reader reads this head before
Compiler accepts it.

At checker.ts:50174:41, getApplicableIndexSymbol builds the array as
Declaration[] by giving mapDefined its explicit IndexInfo and
Declaration type arguments. The public Symbol.declarations contract
stays declarations?: Declaration[]. This is a type-only change with
byte-identical JavaScript.

The original refusal is the mutable-array case in
go/compiler/lower/invariance.go:1917-1918, returned at :1935. The base probe
reproduces it and the road probe agrees with Node. This is one
refusal-scan site and zero lowering-phase sites by the task's table.
It is outside the first stops of createTypeChecker.

The planner pins the single assignment and its function's control
flow, the mapDefined producer and its only insertion, the namespace
binding, and the input and slot declarations. It refuses drift,
reapplication, and mixed line endings including a bare CR.
Compiler ruled the binding proof on #bbssdcy, Nov 30 2026 16:54:09Z.
The planner pins the ordered checker imports and the producer
declaration, and pins no file whole. mapDefined, IndexInfo and
Declaration are held to core.ts and types.ts by the binding guard in
99-seats-fam2-dense-names/barrel-bindings.cjs, whose README says what it
refuses (#g3cpqk3). The shadow scan covers checker.ts module scope and
createTypeChecker. The top-level mapDefined declaration refuses row
checks module scope.

The planner reads all of src/'s TypeScript and each config the
compiler's config extends.

Rounds 16 to 18 used a resolution Program. The clean tree issued
requests outside the input root, and answering them absent let a
different producer win. The planner now uses text and AST pins.

The new Symbol enters filteredIndexSymbolCache and NodeLinks. Its two
lookup paths are property access and JSX intrinsic tags. The cache
returns the same Symbol on a repeated lookup, and the public
getDeclarations method returns the same array as declarations.
The stock witness observed a VariableDeclaration written through that
alias on both paths. Other public clients and general Symbol aliases
remain open as detailed in escape.md. A client can push through the
array getDeclarations() returns (services.ts:720-721). That write is
within the Declaration[] contract at types.ts:6047 and outside the
owner pin's scope. Declaration[] is wide enough
from allocation for any writer allowed by the public contract.

The one listed site is built. test.mutants.md plants a guard that no
longer watches Declaration.
