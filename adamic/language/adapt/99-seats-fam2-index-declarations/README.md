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
The planner pins the ordered checker imports, the entire namespace
barrel, the producer declaration, both tsconfig files and package.json.
It requires relative specifiers along that path. Under the pinned
configuration those specifiers bypass node_modules, package imports,
package exports and self-name lookup. This is family 79's barrel form in
adamic/language/adapt/99-seats-build22-53-predicate-targets. Any upstream change
to pinned text causes refusal by design, including changes to the barrel.
The shadow scan covers checker.ts module scope and createTypeChecker.
The top-level mapDefined declaration refuses row checks module scope.

The planner reads seven inputs. Stock tsc's zero new diagnostics on
the applied tree guards the barrel's 73 other starred modules, whose
files the planner leaves to gate 2. A competing mapDefined export
makes the name ambiguous and stock tsc reports TS2308 at the barrel.
Gate 2 of the type-only tier (Adamic, Nov 29 2026, #bbssdcy 13:04:28Z)
compares stock tsc -p src/compiler diagnostics with the base. Seats'
kit runs it as a Loom job before submit. This is a landing check for
this head. The pin has no go/command/steward/gates recipe for it, so future
changes to the starred modules require their own gate runs.
See tmp-audit/gate2-control.txt and tmp-audit/gate2-second-case.txt.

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

The one listed site is built. The unit and site censuses, public
declaration comparison, whole lane and every-head gates are owed after
review. Seven wrong variants restore the original inference, accept a
drifted writer, drop the barrel pin, drop the config and package pins,
skip the relative-specifier check, check only producer presence, or
skip the module-scope shadow scan.
