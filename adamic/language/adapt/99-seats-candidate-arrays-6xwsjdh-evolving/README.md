# Declare the remaining evolving array elements

Compiler approved one second head on #6xwsjdh (Nov 30 08:55:57Z).
Diagnostics provided the owner inventory and the referenceStatuses
addition. This adapter sorts immediately after the landed
99-seats-candidate-arrays-6xwsjdh.
It follows 99-seats-build22-83-typed-candidates for the annotations and
99-seats-build22-152-inline-number-test for the compiler program.

The 20 push and unshift sites reach go/compiler/lower/object.go:481 when
their receivers read as any[]. A declared element gives the array its
storage type before the writes. The annotations erase in stock TypeScript.

The planner pins each declaration by file, owner chain and name. It
checks every bound reference and the type after the final write.
The annotation names the same type in scope. The expanded signature
union uses SignatureDeclaration, the in-scope name for the same members.
Missing, duplicate or changed pins, a different element, any, shadowed
type names, partly adapted inputs and mixed line endings refuse.

Each declaration and bound reference is pinned by its statement path from
the owner's body as well as by its text. A move, wrap or new enclosing loop
refuses, as checked by `moved declaration into nested block refuses` and
`loop backedge after variances handoff refuses`.

The contract is positional drift plus the element pin, and nothing
about write order (Compiler, #6xwsjdh, Nov 30 18:03:04Z). The head is
type-only: each annotation must equal tsc's evolved element after the
last write, pinned by the printed element, with any refused. A changed
loop condition or an added break changes which values are written, not
their type, and a type change trips the element check. A write through
the published array after handoff must typecheck against the
annotation, and stock diagnostics are compared by identity, so a write
of another type is a new diagnostic. The statement paths pin where each
declaration, write and handoff sits, not the order the writes run in.

Planning refusals happen before any write. An I/O error can still leave
a partial tree: if the first file is written and the second is not,
replay refuses the partly adapted tree; but a short write that truncates
the second file can keep every pin and replay as adapted, since planning
checks pins, not completeness. That is not this head's to fix. Compiler
filed the fix with Correctness, who holds stage3's apply: write each
adapted file to a temporary name and rename it into place.

documentation/rulings.md:443 describes the future evolving-array lowering road.
The annotations give these arrays declared elements. sites.tsv records
the future rule condition for the historical inventory.

## Measured declarations

- checker.ts:7616:23, getAccessStack / ids
  Writes 7618:21, 7621:17. Declared.

- checker.ts:10943:31, serializePropertySymbol / results
  Writes 10958:29. Declared.

- checker.ts:11036:23, serializeSignatures / results
  Writes 11041:21. Declared.

- checker.ts:14499:19, getUnionIndexInfos / result
  Writes 14503:21. Declared.

- checker.ts:17914:19, createTupleTargetType / literalTypes
  Writes 17915:54. Declared.

- checker.ts:25051:19, getVariancesWorker / variances
  Writes 25086:17. Declared.

- checker.ts:26662:19, isMemberOfStringMapping / mappingStack
  Writes 26664:17. Declared.

- checker.ts:33736:19, createObjectLiteralType / indexInfos
  Writes 33738:44, 33739:44, 33740:44. Declared.

- checker.ts:35972:15, getSpreadArgumentType / names
  Writes 35996:17, 35999:17. Declared.

- checker.ts:38550:15, getRestTypeAtPosition / types
  Writes 38555:17, 38559:17. Declared.

- checker.ts:38551:15, getRestTypeAtPosition / flags
  Writes 38556:17, 38560:17. Declared.

- checker.ts:38552:15, getRestTypeAtPosition / names
  Writes 38562:13. Declared.

- checker.ts:41305:15, checkTemplateExpression / types
  Writes 41312:13. Declared.

- executeCommandLine.ts:333:15, getPrettyOutput / res
  Writes 350:13. Declared.

- tsbuildPublic.ts:1593:9, getUpToDateStatusWorker / referenceStatuses
  Writes 1625:26. Stopped.

referenceStatuses is unannotated because ProjectReference is unavailable
at that declaration. The other two read-only neighbors in
getSpreadArgumentType and createResolver remain outside this head.

The census at main 5c73581a, both passes (Loom J-gjm99v1, J-k1jgyn3):
0 units newly stopping, 1 unit whose first stop moved. createTypeChecker's
first stop stays at checker.ts:1986:26, ahead of the 13 checker.ts arrays,
so their sites are behind it and not yet in the site census.

- Exposure: generateOptionOutput (executeCommandLine.ts) moves from
  executeCommandLine.ts:350:13 NotYet "an array of any" (res, cleared)
  to executeCommandLine.ts:376:17 NotYet "a case whose type differs from
  the switch's", family 35, already on the meter's reason list. It is the
  next stop in a unit that didn't lower before, so it is not new.
- Reworded, same Refused kind and position: the casts at
  checker.ts:9946:40, checker.ts:9947:45 and checker.ts:10364:21 now name
  their source as SignatureDeclaration[], the alias these annotations
  use, where the base spelled the 14-member union out.

The site census (Loom J-qe0zact against J-zpfb5pc) shows the one cleared
site, the one exposed site and the three rewordings, and the restore
(J-89ywe51) equals main site for site.

adapter-table-mentions: These edits rely on no table declared by tsc.

Wrong versions change a union, read at the declaration, omit a site,
choose the wrong owner, skip the line-ending guard or restore the input.
Loom owns the site and unit censuses, stock and declaration gates, the
sealed lane, the restoring census, and the wrong-version kit.
A reader reads, then Diagnostics reads, then Compiler accepts.
