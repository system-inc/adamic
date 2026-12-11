# Type the signature caches and clear completion candidates

Diagnostics' brief and Compiler's Nov 30 placement on #6xwsjdh cover
createTypeChecker's first two lowering stops in checker.ts.

At checker.ts:1996:17, the first cache push reads an evolving empty
array as any[]. The other cache has the same shape. Give each array a
readonly tuple element type matching the links and cached value its
push supplies. This keeps the inferred any element away from
go/compiler/lower/object.go:481. The declaration follows
99-seats-build22-83-typed-candidates and documentation/rulings.md:39.
TypeScript erases both annotations. The adapter sorts immediately
after 99-seats-build22-98-links-classes, which asserts the original
signature cache declaration and leaves the imported NodeLinksShape
and SymbolLinksShape interfaces. The bare names identify local classes.
The links getters return the imported shapes. The cached type tuple
takes its value from the local read of symbolLinks.type.

At checker.ts:1978:9, the length assignment reaches
go/compiler/lower/never_refused.go:56. The existing candidate array uses
splice(0) between the two fills and discards its result. The array's
identity and element order in each pass are preserved. The reset keeps
reorderCandidates' empty-array assertion true on the second pass.
The Node witness checks initial lengths 0, 1 and 3, including deleted
indices. This is the JavaScript-changing shape in documentation/rulings.md:332,
99-correctness-tracing-length and 47-host-errors.

This adaptation assumes unmodified standard library intrinsics. A getter
installed on Array[Symbol.species] before tsc loads is outside the
contract under Adamic's Nov 23 reading, as on literal pairs and optional
strings. In review-ze's witness the head reads the getter and throws
RangeError while stock returns, a difference only such a host can see.
With ordinary intrinsics the receiver, second pass, order, reads and
every failure path stand.

The adapter finds both functions directly inside createTypeChecker.
It pins the cache declarations and their bound pushes and restore loops,
and the completion candidate declaration, passes, collection loops,
reset and set return. It pins the four import specifiers and the symbolLinks
type read. Missing, duplicate or changed pins, extra bound references,
partly adapted input and mixed line endings refuse before writing.
A bare CR refuses on initial input and replay, with planner and CLI rows.
Each test reads this adapter's snapshots. The recorded-pass witness
supplies runWithInferenceBlockedFromSourceNode,
runWithoutResolvedSignatureCaching and getResolvedSignatureWorker as
instruments. A separate test compares the stock and adapted stock
bundles on an overloaded call and a value with no call signatures.

The first lowering stop moves past both sites, measured at c2ecf17d on
main 9d68a7b7 by both unit census passes (J-8kwm1mb entry, J-97h169b
directory): createTypeChecker now first stops at checker.ts:1986:26,
NotYet "a Map or Set going where a plain object type is held"
(family 70 on the Nov 22 meter). That line is unchanged by this head
and the reason is on the meter's reason list, so it is an exposure,
not a new stop (Adamic's Nov 22 and Nov 27 rules), and 0 units newly
stop. The site census clears 1996:17 and lists 1986:26 as its one new
site, and the restore brings back the base list site for site.
Diagnostics' J-3re4yb8 counted 247 sites in the unit's refusal scan,
so the unit stays stopped.

adapter-table-mentions: The edits rely on no table declared by tsc.

Wrong versions target the bare NodeLinks name, the wrong cachedTypes
owner, splice(1) and the mixed-ending refusal. The restoring version
brings back the two stops for the site census. A reader reads the head,
then Compiler accepts. Loom owns both unit passes, the site and value
counts, whole-tree declarations, the sealed lane, every-head gates,
and the wrong versions with their control.
