# Cause 32: path-keyed failed-lookup directory watches

Compiler delegated this internal adaptation to Seats on #k8ed1f2.
Optimizer's Nov 27 table at main 520984b2 records one refusal at
resolutionCache.ts:652:9 in createResolutionCache (unit 581:1).
The adapted base at main acc5ff95 returns the shorthand at line 652.

ResolutionCache.directoryWatchesOfFailedLookups takes the key type Path from
the one Map that createResolutionCache stores in it (upstream line 628).
The adapted compiler declares the member at resolutionCache.ts:101 and
infers the local at :630. The only set call is at :1334. The object
returns the local by shorthand at :652. Cache cleanup also clears or
deletes entries on the local.

The harness path is read-only. In src/harness/incrementalUtils.ts:269,
the member goes to Map<string, ...> parameters at :371. The verifier
calls verifyMap at :372. Its definition starts at :437 and uses
forEach and get at :443 and :444. The release assertion reads size at :286.

ReadonlyMap was the first form. It was removed because the harness passes
the member to a mutable Map<string, ...> parameter (incrementalUtils.ts:269,
99-readonly-family3-views/README.md:210, J-vw1mey7). Map<Path, ...> keeps that
parameter compatible. The harness check runs hereby local and hereby tests
from the repository's stage3/typescript install. Cause 27 also uses the true
key type in resolutionCache.ts.

This is type-only. The ResolutionCache interface is marked @internal, so
the type argument does not appear in published declarations. Changing that
argument leaves the JavaScript byte-identical.

The adapter pins one top-level interface member, its Map arguments, the
unannotated const with a new Map<Path, DirectoryWatchesOfFailedLookup>()
initializer, and the shorthand in the function's returned object.
It refuses missing,
duplicate or changed pins before writing. Refusal (f) covers an explicit
annotation on the local. Even a matching annotation is refused. The local
and returned object checks apply when the member already uses Path.

The pins and name screen check the file's own text and declarations.
The screen allows ordinary imports and the single top-level exported
DirectoryWatchesOfFailedLookup interface. Refusal (g) covers a shadowed
Map. On the adapter's own -after tree the proof checks (1) that the
local and ResolutionCache member have the same checker type object as
Map<Path, DirectoryWatchesOfFailedLookup> and (2) that Map and
MapConstructor are declared only in stock lib files. Real set calls
with string and Path keys supply separate diagnostic evidence. Controls
(p1), (p2), (p3) and (p4) cover a shadowed constructor, a global Map
merge, a generic overload and an overload of different arity.

The claim is the member's declared key type, and any set called on the
member or the local takes Path. A write through another static type, a
Map<string, ...> alias of the Map<Path, ...> or Map.prototype.set.call
on the local, is tsc's own unsoundness, which this adaptation doesn't
open; Adamic's lowering refuses both, the alias as an invariant mutable
view and the any-typed receiver at the relation. Check (2) trusts the
installed lib directory, the locked-package premise every adapter
stands on, so an edited private copy of TypeScript's lib is outside it.

The test uses the adapter's before and after refs. The ReadonlyMap wrong
version fails the after-type row and is expected to fail the harness build.
The unchecked-key wrong version first fails refusal (a). The two-member
wrong version fails the every-other-member row before exact substitution.
The unchecked-annotation wrong version first fails refusal (f).

Loom owes the unit census in both passes, the sealed lane on head and
control, whole-tree stock JavaScript and declaration identity, the
every-head gates, and the wrong versions with their control.
