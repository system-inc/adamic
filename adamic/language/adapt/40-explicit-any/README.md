# Explicit any owner adaptation (partial)

Some records this page links were removed Dec 3 as dead evidence; they are in git history at adamic/language/adapt/40-explicit-any/evidence/.

Rule 103 also owns PathPathComponents's declaration shape (optimizer task
z5d0jye). The brand planner accepts exactly four reviewed declarations: the
upstream any intersection, the undefined intersection, the previous non-generic
interface, and this final generic interface:
`export interface PathPathComponents<T extends Path = Path> extends Array<T> { __pathComponensBrand: undefined; }`.
Every other spelling is refused; replay of the final interface makes zero edits.
The extension carries its base's own type argument, as SortedArray<T> does,
so Adamic can retain a phantom array extension as its base. All 13 uses remain
bare and obtain Path from the default. The original `__pathComponensBrand`
spelling is intentional. No value code or consumer declaration changes.

PathPathComponents is internal: it is absent from TypeScript 6.0.3's
`tests/baselines/reference/api/typescript.d.ts` and from
`go/progress/lane/sanctioned-api.json`. This amendment adds no API sanction row. However, sanctioned-api.json pins
class-rules.json as a proof input: regenerate its proof hash and shard-plan.json’s
runtime hash whenever that rule file changes. The sanction count remains 267, so
test_check.py’s count stays unchanged. No other adaptation pins the declaration.

Run `NODE_PATH=adamic/language/api/node_modules node adamic/language/adapt/40-explicit-any/path-components-check.cjs TREE`
after full apply. This read-only check rejects a restoring mutant containing
the previous non-generic interface. `classes.cjs.plan` handles the four states
through the existing brand-edit plan. `class-proof.cjs` independently reconstructs
the declaration from rule.after and rule.owner, retaining the emitted scope's
modifiers and indentation; its projection contains no hardcoded owner or base.

The fresh before/after proofs, complete use inventory and path.ts-only full
latent census are recorded on `typescript/path-components-evidence`, outside
adamic/language/adapt, in `stage3/evidence/path-components-3`.

Both fresh full applies pass at fb1c8d3b72de2686c486cf97685079589308dafd.
Final main base 0c7052759671347775615af5b4a8028dd8688af8 changes only an excluded
Go test: every adaptation and emission input is byte-identical. The compiler
builds, type checks and censuses are refreshed on that final base; see the
separate tip-equivalence evidence. The generic post-40 replay changes zero of 747 files; restoring the
non-generic interface makes the check exit 1. All ten JavaScript outputs and
both public d.ts files are byte-identical. Adamic types reports zero diagnostics
on all 79 roots, and stock tsc under Adamic's options reports zero on both trees.
All 13 uses remain bare, including ten Readonly references and zero casts.
The path.ts-only full census retains 20 NotYet, 6 Refused and 32 Boundary sites.
Eleven finding identities at ten locations change only the displayed type from
PathPathComponents to PathPathComponents<Path>; every site is listed in the
separate evidence. The getPathComponents overload-result refusal remains.

The ResolvedConfigFileName amendment (#666zzs5) is a separate pinned never-to-undefined
phantom-brand class in this adaptation, with its own per-adaptation API sanction.
See BRANDS-UNDEFINED.md for the proof and validation.

Records this page linked were removed from the tree on Dec 7 and Dec 9 and are kept in git history before those dates.

Current hasProperty amendment, task b5w3ycg: the final helper is generic over
T extends object, with map: T and its original body. Its whole-owner planner
and pins live here in hasproperty.cjs and hasproperty-owner.json. The early
phase keeps the original object spelling for downstream adapter stability;
99-correctness-core-assign invokes the same owner's final generic phase.
See [the measurement and proof](../99-correctness-core-assign/README.md).
The object-only helper described in the original proof below is historical.

The enum namespace views now use double Readonly under task 52zja36.
See READONLY-VIEWS.md for the amendment and verification status.

Current progress: 75 tokens removed, 135 left. The opaque solution-builder timer slot uses unknown; see TIMER-SLOT.md. Four Error host-member assertions are removed; see ERROR-HOST.md. The 36 phantom brand sites use undefined, isArray takes unknown, and the filesystem stat local carries Stats | Dirent | undefined. See BRANDS-UNDEFINED.md and PROGRESS.md
for the combined 10+30+40 proof and reproduction. The section below records
the original three-owner proof and its historical commands.

This unit currently removes three of the 210 explicit any tokens in 28 original
TypeScript 6.0.3 compiler files. It does not complete the unit's requested census.
There are 207 tokens left, each retained in evidence/sites.json with a reason.

The adapter uses stock typescript@6.0.3's parser and edits only these declarations
in src/compiler/core.ts:

- length, line 22: inferred T in readonly T[]. The body reads only length and
  tests undefined; callers retain their array element types.
- toOffset, line 965: inferred T in readonly T[]. addRange and elementAt pass
  arrays of their own T; the body reads length and performs number arithmetic.
- hasProperty, line 1266: object. Its body calls Object.prototype.hasOwnProperty
  with the object and key. Consumers include Node, SourceFile, PackageJson,
  arrays, functions, and formatting settings. No dictionary value is read.

No unknown substitution or consumer edit is made. An exploratory MapLike<T>
parameter for hasProperty exposed index-signature errors, including callers
outside src/compiler. evidence/exploratory-generic-build.log preserves every
build diagnostic from that rejected contract. The final object parameter is
chosen from those actual uses at the owning declaration.

The remaining 207 sites are now classified by semantic pattern in
CLASSIFICATION.md, with exact token locations and proposed
owner rules in evidence/classification.json. They have not received the complete
owner-and-consumer proof needed to promise their replacement types. In particular, assertions, dynamic constructors, brands,
JSON pipelines, timers, and heterogeneous callbacks cannot be repaired by a
uniform replacement. Their reasons identify the outstanding contract work;
they are incomplete sites, not claims that the adaptation is impossible.

## Reproduce

Use stage3-base at 8728405135d329efc12c837a7a6c293234abbe1c in a separate
checkout, and stock TypeScript 6.0.3 from its adamic/language/api lockfile. Main does not
contain the pipeline yet. Add this directory to that checkout's adamic/language/adapt
when integrating. The adapter accepts exactly one prepared upstream tree and
is discovered by apply.sh's existing numeric ordering.

Run commands from the Adamic repository after sourcing the setup environment.
Set NODE_PATH to the installed stock 6.0.3 API directory. A fresh pipeline tree
contains the generated diagnostic input and no source adaptation beyond setup.

```sh
npm run build --prefix "$tree" > before-build.log 2>&1
node adamic/language/adapt/40-explicit-any/verify.cjs before "$tree" "$proof" > before.log 2>&1
node adamic/language/adapt/40-explicit-any/adapt.cjs "$tree" > adapt.log 2>&1
npm run build --prefix "$tree" > after-build.log 2>&1
node adamic/language/adapt/40-explicit-any/verify.cjs after "$tree" "$proof" > after.log 2>&1
node adamic/language/adapt/40-explicit-any/verify.cjs mutants "$tree" "$proof" > mutants.log 2>&1
node adamic/language/adapt/40-explicit-any/adapt.cjs "$tree" > idempotence.log 2>&1
go/progress/oracle/run.sh "$tree" "$oracle" > oracle.log 2>&1
```

Run build and oracle sequentially on a tree. Before/after proof snapshots retain
all original compiler source hashes, AST any sites, stock pre-emit diagnostics,
and every .js/.mjs/.cjs hash under built, including test output. Every declaration
output is compared to the pristine artifact with only the two emitted owner
signatures replaced. toOffset is private and does not appear in declarations.
Public typescript.d.ts must consequently remain byte-identical.

Source maps and .tsbuildinfo are metadata, not emitted JavaScript, and are not
claimed identical. Generic declarations shift source columns in maps. The proof
checks every emitted JavaScript file, not just the compiler bundle.

Stock compiler checks supplement the upstream locked build, which uses the
TypeScript version in upstream package-lock.json. Adamic's full uncached gate,
its adapted-tree census under sounder regex libraries, composition with units
10 and 20, and native compiler execution are not covered by this partial unit.
There are no fixture files: this is a source adaptation rather than a fixture
bucket. No other unit or production compiler file is edited.

Source snippets in evidence are from Microsoft TypeScript 6.0.3, copyright
Microsoft Corporation, licensed under Apache-2.0. Upstream source stays in the
external scratch checkout.

Validate the complete classification and its five failing mutants:

```sh
node adamic/language/adapt/40-explicit-any/classify-check.cjs "$tree" > classification-check.log 2>&1
```

The follow-up stops without new source edits: JSON/config is the largest class
(38), and its whole-class rule requires checked runtime input narrowing.

## Filesystem entry classification

Site 138 at sys.ts:1853 now uses `import("fs").Stats | import("fs").Dirent | undefined`.
Both assignment branches require the union: statSync can return undefined,
and readdirSync supplies Dirent. The existing continue narrows the optional
stat before isFile/isDirectory. This local annotation emits no API declaration.
The class rule checks the exact declaration line and VariableDeclaration
AST owner inside getAccessibleFileSystemEntries; a second pass makes no edit.

After apply and npm ci, reproduce the full upstream build comparison and mutant:

```sh
NODE_PATH=<stock-typescript-6.0.3-node_modules> node adamic/language/adapt/40-explicit-any/filesystem-proof.cjs <adapted-tree> <proof-directory> > filesystem-proof.log 2>&1
```

The proof compares every emitted JavaScript and declaration hash across builds
with only this annotation changed, plus sys.ts's own stock JavaScript emission.
It runs a real `let stat: string` mutant through upstream's npm build, requires
TS2322, then restores and successfully rebuilds. Source maps and build metadata
are outside the byte identity claim. See evidence/filesystem for measured results.

## ArrowFunction name amendment (#py82sgy cause 1)

The node factory leaves the name key absent on an arrow function, so a read
returns undefined. Adamic and Compiler ruled that a public adaptation may only
add truth. This amendment declares the member as `readonly name?: undefined;`.
The owner checks the exact member text and SHA-256 in both states. Applying
the after state writes zero files. The public API sanction replaces the
whole property signature, including the optional marker.

The brands proof's `arrow-before` and `arrow-after` modes compare the fully
applied, built main and amended trees. The after check rejects the required
name mutant. The sanctioned API freshness test rejects removal of the row.
