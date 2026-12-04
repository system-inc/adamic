Some records this page links were removed Dec 3 as dead evidence; they are in git history at stage3/drivers/scanner/evidence/.

## Main 87ad5a4f, October 14

Follow-up: the literal one-command rerun now prepares its own gate inputs and
reaches the identical seven stops from a cold stage3 cache, without PYTHONPATH
or manual preparation. Exit 1 is scanner-blocked after 166.323s on the same main.
[Regression failure, fixed-run summary and diagnostics](evidence/main-2026-10-14/rerun-2/REPORT.md).

Native scanner remains blocked: both split modes refuse MapLike at
`corePublic.ts:9:5`. Node still emits 509,014 skipped-trivia tokens and
860,418 retained-trivia tokens (1,369,432 total), with 466 errors across 81 files.
Both full-tree Node comparisons exit 0; both token-end mutants exit 1.
No native scanner comparison, native-output mutant or runtime timing is available.

Ordered stops from the unchanged runner, in discovery order:

1. `corePublic.ts:9:5` (October 8 #1 (MapLike index signature)): Adamic 0.1 refuses an index signature; use a Map, which keeps keys in the order they were added
2. `debug.ts:14:14` (October 8 #3 (Debug unchecked Error cast)): Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)
3. `diagnosticInformationMap.generated.ts:13:34` (October 8 #4 (diagnostic factory unchecked cast)): Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)
4. `utilities.ts:65:22` (October 8 #5 (Uint16Array element type)): stage 0 can't lower typed array element type Uint16Array yet
5. `scanner.ts:3510:67` (October 8 #7 (UTF16 worker unchecked String cast)): Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)
6. `core.ts:107:20` (October 8 #8 (new Array(length) with holes)): stage 0 can't lower new an Identifier yet
7. `scanner.ts:778:15` (new): stage 0 can't lower destructuring a string yet

Only stop 1 is on the unchanged scanner. Stops 2 through 7 are behind
discovery placeholders. Stops 1 through 6 have freshly rerun Node-success
and matching build-failure witnesses; stop 7, `{ length } = scanIdentifierParts()`,
halts the walk because the catalogue supplies no freshly verified witness.
This seven-stop walk is not an exhaustive census. Unreached October 8 stops
are not claimed retired.

The literal first rerun on d072c133 failed at apply because its copied pipeline
could not import caches. A helper-path retry then required pinned gate inputs.
Preparing those scratch prerequisites allowed the measured run on fetched main
`87ad5a4fe0b2ddf75adcde9d326e9d67edc1f2e4`; no extra refs were merged. nproc=5.
Compiler build passed in 4.431s; runner setup passed in 59.532s; total 128.141s.
No phase exceeded 30 minutes. The initial fetch took 1174.462s and was watched.

[Summary, all phase timings, prerequisite failures and raw diagnostics](evidence/main-2026-10-14/REPORT.md).

## October 8: scanner-owned any sites removed

Permanent adaptation 42 types the private diagnostic payload as string | number
and keyword storage as Map<string, KeywordSyntaxKind>. The own driver callback
uses string | number | undefined. The three preceding landing-base observations
10, 12 and 14 are gone at their respective discovery checkpoints. Restoring
each original annotation/inference reproduces its exact any diagnostic.

The real native scanner still stops at corePublic.ts:9:5 in split 0 and 1.
Discovery controls now reach string/number concatenation, untyped entry-pair
lowering after the MapLike placeholder, and union JSON.stringify in the driver.
These are compiler work; the map observation remains placeholder-dependent.
All Node comparisons retain 509,014 skipped-trivia tokens and the full coverage
dump. No native scanner binary or runtime timing is available.

See [adaptation 42](../../adapt/42-scanner-any/REPORT.md) for main/42 lane and
public declaration proof, and [native checkpoints](evidence/scanner-any/REPLAY.md).

## October 8: landing compiler measured alone after 44 combined-merge conflicts

Fresh scratch uses cloud/land-area-next 28285421, containing compiler area-next
337aa466. Merging combined records/library 2648ad33 conflicted in exactly 44
paths, captured before abort, with no hand resolutions. Measurement uses the
landing branch alone. Compiler build passed in 185.816s; setup took 63.387s,
nproc=5. Installing its pinned @types/node prerequisite enabled the real runs.

Both native scanner modes stop at corePublic.ts:9:5, MapLike's index signature.
Past discovery placeholders, Debug's mutable namespace export and Error-as-any
cast also stop the build. An independent typed capture control finishes on Node
but refuses node:globals.ErrorConstructor.captureStackTrace on this base.
Both complete Node dumps match the full-tree reference, and both exactly-one-byte
Node mutants are caught. No native scanner binary or timing exists.

Fifteen distinct witnessed failures are retained: fourteen lowering stops and
one clang pointer-return error, discovered after a never-return placeholder.
The latter also reproduces independently in a three-line Node-success program.
Repeated signature diagnostics and induced unreachable-code checker errors are
excluded; placeholder-dependent observations are explicitly qualified.

[Exact conflicts, ordered stops, witnesses and controls](evidence/land-area-next/REPORT.md).

## October 8: combined records-library merge closes MapLike admission

Fresh scratch dbd7a7c8 cleanly merges current main 6998ebc2 and combined branch
2648ad33, containing library e40216f2 plus records/named-index support. No hand
resolution or compiler/adaptation source edit was made. Compiler build passed
in 186.725s; setup passed in 54.226s with nproc=5.

The previous measured order 1, corePublic.ts:9:5 MapLike index signature, is gone.
Its unchanged type-only witness prints ok on both Node and native; diff passes,
and a one-byte native-control mutant is caught. Both real scanner modes now
stop at debug.ts:7:1, namespace refusal. Previous measured orders 2 through 15
remain as fresh orders 1 through 14. Fresh order 15 is an optional-parameter
function value in the throwing Debug placeholder, explicitly dependent on that
replacement, as is fresh order 13. No original namespace claim is made from them.

Both full-tree Node diffs pass and both one-byte Node-output mutants are caught.
Fifteen fresh witnesses finish on Node and reproduce their Adamic diagnostics.
No native scanner binary, token comparison or native timing exists.

[Combined compiler report, controls and ordered stops](evidence/combined-records-library/REPORT.md).

## October 8: clean records rebase still conflicts with library

Fresh scratch af708e4e merges current main ffe6efc1 and library b05a9306.
The requested clean records/named-index rebase fcddeb29 conflicted in six files
against that combination and was aborted and skipped without hand resolutions.
The previous hand-resolved checkout is excluded from this measurement.

Compiler build passed in 141.791s. Scanner split 0 and 1 still stop at
corePublic.ts:9:5. Both full-tree Node diffs pass, both exactly-one-byte Node
output mutants are caught, and fifteen fresh Node-success/build-refusal
witnesses reproduce the preceding fifteen ordered stops. No native scanner
comparison, native timing or records feature integration is claimed.

[Fresh integration and ordered-stop evidence](evidence/clean-records-rebase/REPORT.md).

## October 8: scratch records resolution stopped at verification

A scratch-merge measurement resolved the six conflicts from records-lowering
456c981b against the existing b05a9306 scratch base, which includes main efe9f404.
The Go compiler built in 10.315s, but its targeted tests failed: nullable-record
admission disagrees with the records refusal test, the Buffer typed-array view
reports a changed diagnostic, and the automatically merged JSON runtime passes
an enum where main now requires a schema pointer. The semantic integration in
internal/lower/expression.go is not verified. Scratch remains uncommitted and
never pushed. No scanner rebuild or native comparison follows this failed
prerequisite. No blocker retirement or mutant catch is claimed.

[Scratch-merge report, each resolution and raw test logs](evidence/scratch-records-merge/REPORT.md).

# Scanner blockers

## October 8: records follow-up, both requested merges skipped

Tried named-index-records c20e5b56 and records-lowering 456c981b (includes
70fb62b1) on the existing b05a9306 scratch. Both conflicted, respectively in
17 and six files, and were aborted and skipped without compiler edits.
Compiler rebuild passed in 1.968s and produced the same binary SHA256.

Both native scanner modes still refuse corePublic.ts:9:5, the MapLike index
signature. Both fresh Node streams match the full-tree reference byte for byte;
509,014 skipped-trivia tokens, 860,418 retained-trivia tokens and 466 errors.
Both fresh token-end mutants fail diff. No native scanner comparison or timing
is available, and neither records feature is claimed integrated or tested.

[Fresh ordered evidence](evidence/native3-records/REPORT.md) contains fifteen
successive stops and fifteen rerun Node-success/build-refusal witnesses.
Discovery placeholders have the same limits as the preceding native3 run,
including the Debug-dependent observation 14 and whole createScanner removal.
No compiler, adaptation or oracle fixture change is on the delivery branch.

## October 8: native unit 3, library merged and front-3 skipped

Scratch compiler b05a9306 includes main efe9f404 and library's 2bf78f6a /
0ab7c2bd fixes. front-3 a36d1c04 conflicted in 23 files and was aborted and
skipped as requested. No compiler or adaptation edit was made.

Both ADAMIC_NATIVE_SPLIT=0 and split=1 with five jobs stop at
corePublic.ts:9:5, refusing the MapLike index signature. Both slice Node streams
match the complete full-tree reference byte for byte: 509,014 skipped-trivia
tokens, 860,418 retained-trivia tokens and 466 errors. Both end mutants fail diff.

[The ordered report](evidence/native3/REPORT.md) records fifteen successive
observations, throwing discovery placeholders, and a small successful Node
program that reproduces each diagnostic. Observation 14 depends on replacing
Debug's namespace with an object of functions. None of the behind-placeholder
results constitutes a native scanner proof.

**Gone in the isolated control:** the missing captureStackTrace static method.
Typed capture-stack-marker-control.a builds and prints ok on both Node and
native; a one-byte native-control output mutant fails diff. The marker-bearing
probe separately fails TS2769 because {} is not Function. The real scanner
stops earlier, so no scanner native-output mutant or timing is claimed.

**Historical retirement status unavailable:** the referenced October 8 list
is absent from BLOCKERS.md at all three fetched refs. Existing October 7 notes
remain intact; no unseen fifteen-item list is marked closed by inference.
All hashes, conflicts, raw diagnostics, witnesses and setup timings are in
[evidence/native3](evidence/native3/REPORT.md). No new oracle fixture was added.

## October 7: developer-tools split compile on and off

Merged area/developer-tools 2adf65c2 without conflicts into scratch 64d47034,
retaining the previous front-2/records/library integration. Rebuilt compiler
successfully. nproc is **5**. Tried the unchanged scanner slice with
ADAMIC_NATIVE_SPLIT=0 and with ADAMIC_NATIVE_SPLIT=1 ADAMIC_NATIVE_JOBS=5.
Both stop at the same Error-as-any refusal in debug.ts:14:14. Both Node
streams contain 509,014 tokens and match the full-tree oracle (empty diff).

`adamic c` refuses at the same location before writing C (stdout 0 bytes).
Therefore no scanner generated-C byte/line count, clang wall time (unsplit,
split cold or warm), or binary size is available. Zero stdout is a failed
emission, not a zero-sized generated program; clang is not reached.

Added build_metrics, explicitly run inside the integrated compiler checkout
(`go run ./stage3/drivers/scanner/build_metrics GENERATED_C NEW_OUTPUT 5`).
It prewarms the release runtime, then times native.Build unsplit, split with
cold object cache, and split with warm object cache. The new private cache
keeps cold/warm observations separate from unrelated programs. Its wall scope
follows CLANG_UNITS.md: splitting, preprocessing, cache checks, clang compilation
and linking; C generation and Go startup are excluded. This includes API
bookkeeping rather than pretending to report pure optimizer phase time.

Validated the helper on the unchanged admitted MapLike probe only. All three
binaries print `ok`, byte-identical to Node; a one-byte mutation of warm-split
native output is caught (diff exit 1). These control measurements do not stand
in for scanner measurements. Raw numbers and scope are in
evidence/split-control-metrics.json. No compiler change or scratch merge was
pushed. Evidence: split-run.json and split-*.log/.diff.

## October 7: records closes MapLike, next real gate is Error's any cast

Scratch 06b7f7b3 contains newest area/stage3 4ad53a4, front-2 860a0d5
(which includes import-cycles 779ff9d), library/qualified-as-const 8280fd08,
records-lowering 70fb62b1 and runtime-records 754e6667, retaining prior scanner
features. All five requested tips are ancestors. Compiler rebuild succeeds.

**MapLike blocker closed:** unchanged probes/index-signature-type-only.a
compiles and prints `ok` natively, identical to Node. The pure mutable
string-indexed type-only declaration is admitted; this probe needs no additional
compiler fix. Changing one byte of this probe's native output is caught by
diff (exit 1), scoped to the probe rather than scanner output.

**RED, exact next real failure:** `debug.ts:14:14: Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)`.
The expression is `(Error as any)` in Debug.fail's captureStackTrace condition.
The existing unmodified error-constructor-value.a is the minimal program:
Node prints `captureStackTrace available`; this compiler refuses its cast at
2:6. Error as a value is implemented in the scratch merge; the checked-cast
preflight now refuses the cast to any before the Error value lowering gets it.
The source also has the same cast in the subsequent capture call. No Error
stub, removed capture operation, or unchecked compiler admission was added.
As previously assigned, removal of these casts after admitting the pinned Node
declarations belongs to adaptation 40's unit, not a scanner source bypass.

Records merge lowering conflicts: expression.go combines recordExpression with
enum/namespace/Error dispatch; refusals.go replaces the blanket index-signature
refusal with recordLiteralRead, recordStorageView, recordElement and delete
admission while preserving all existing feature checks. The runtime branch was
already an ancestor of records-lowering. Updating front-2 conflicts only in
oracle counts. Two scratch rooted-filename API conversions were needed in
expression.go and records.go. No compiler edit or scratch merge was pushed.

The unstubbed scanner still emits 509,014 Node tokens over all 81 files; the
full-tree diff is empty (exit 0). Token end+1 mutant is caught (exit 1). Native
scanner binary, token diff, timings and size remain unavailable at this refusal;
perf is not installed. No further stub discovery or full compiler gate was run.
Evidence: records-run.json and records-*.log/.diff.

## October 7: front-2 plus explicit import-cycles and library loader, real run

**RED, exact first failure:** `corePublic.ts:9:5: Adamic 0.1 refuses an index signature; use a Map, which keeps keys in the order they were added`.
This is the reached type-only `MapLike<T>` declaration's `[index: string]: T`,
from upstream corePublic.ts:14. No body lowering or ownership pass is reached.

Scratch 6ade8c38 includes newest area/stage3 4ad53a4, front-2 80fb9b75, explicit
import-cycles 779ff9d, library/qualified-as-const 8280fd08, and the previous
scanner feature integration. All four requested refs are ancestors. Compiler
build succeeds; the safe import-cycle probe prints `1` natively. This retires
the previous conservative cyclic-import stopping point. Lowering conflicts and
scratch API resolutions are reported in evidence/front2-conflicts.md; none are
pushed as compiler changes. No stubs or new source adaptations were used.

Minimal reproduction: probes/index-signature-type-only.a. Node prints `ok`;
stage 0 refuses its index signature at 3:5. The control omits only the interface,
prints `ok` natively, and matches Node (diff exit 0). Flipping exactly one byte
of that native control's output (`ok` -> `nk`) is caught by diff (exit 1).
This is a native **control** mutant, not scanner native output. The runner also
contains the requested one-byte scanner native-output mutant, for when it builds.

Node scanner over all 81 files still emits 509,014 tokens, 27,879,197 bytes,
SHA256 c1a9f239790e158cc4471aa6c9273ff678cb32e5890b3d4c95e077ee90c61b0f.
The full-tree diff is empty (exit 0), and the token-end mutant is caught (exit 1).
Native scanner diff, best-of-three timings, and scanner binary size are unavailable
because compilation stops. perf is not installed here. measure.py will record
all three user CPU times and binary bytes and attempts instruction counting when
a green native comparison exists. Full compiler gate was not run.

This is a compiler admission blocker for a reached type-only string-indexed
record. Replacing it with Map changes TypeScript's declaration; silently dropping
it would violate the slice contract. No further bypass discovery was done.
Evidence: front2-run.json, front2-*.log/.diff, and front2-conflicts.md.

## October 7: real unstubbed run after library Error and non-null tip

Scratch compiler e034d3d merges library-error-value 6469f37 and non-null-check
a02613e, retaining the earlier feature integration. Compiler build passes;
the original error-constructor-value.a probe prints `captureStackTrace available`
natively. No Error capture stub or discovery bypass is present. Selected
validated adaptations remain 52, 53, 54, 55, 56, 57, 59, 81, 82, 85; 58 is retired.

**Next real blocker, before lowering:**
`diagnosticInformationMap.generated.ts:13:45: Adamic 0.1 refuses a conservative refusal of an imported binding read during cyclic module evaluation [nexus/correctness-no-import-cycle-load-time-read]; defer the read until module evaluation finishes or break the import cycle (#xjdce2d)`.
The read is `DiagnosticCategory.Error` in the Diagnostics initializer. The
order-preserving slice retains types.ts -> _namespaces/ts.ts -> generated
diagnostics -> types.ts. The interim guard rejects all top-level imported
reads in a cyclic program, including initialized exporters and enum members.
This is an observation on the scratch merge, not a claim of unsafe execution.

Minimal program: probes/cyclic-initialized-enum/{main,barrel,types,reader}.a.
Stock TypeScript 6.0.3 on Node prints `1`; stage 0 refuses reader.a:2:23 with
the same diagnostic. codex/import-cycles tip 7b2c3f2 was fetched and inspected:
it still installs conservativeLoadTimeReads; the public runner admission seam
is TODO #xjdce2d. Needed compiler change: prove safe imported reads using actual
module evaluation order (including const-enum reads), while refusing premature
value reads. No source adaptation was made: deferring Diagnostics changes
verbatim declarations, and removing barrel cycles discards the evaluation-order
proof the shared slicer now preserves. Native build and native token diff stop
here; no further stub discovery or full compiler gate was run.

Node over all 81 corpus files emits 509,014 tokens, 27,879,197 bytes, exactly
matching the full-tree oracle (diff exit 0). Token end+1 mutant is caught
(diff exit 1); unmodified comparison control exits 0. Evidence: error-real-*.

## October 7: slice evaluation order and reference-chain repair

Shared tool now retains the original runtime graph and binding modules.
Scanner still has 89 code declarations in eight files; 70 import-only/facade
modules preserve the original 78-module evaluation graph. Node matches all
509,014 tokens. Parser driver reaches 1,988 code declarations in 26 files,
41,677 code-span lines; its full 35,456,964-byte dump matches the full tree.
Reverse-import mutants fail Node on both slices and specifically fail the
ordered-import audit while declaration bytes remain intact. --why identifies
the old static Debug enum lookup as a false whole-barrel expansion; no
reachable dynamic namespace member is dropped. See stage3/slice/WHY.md and
evaluation-proof.json. This is a Node/tool proof, not a refreshed native run.
Library Error SHA is still awaited; no new behind-stub discovery is done.

## October 7: silent miscompile isolated behind the discovery stubs

**Found behind a stub, on the unpushed integration compiler, not attributed to
a feature branch alone.** The heavily stubbed scanner built after further
bypasses below. Identical scratch source on Node emits six tokens for
`let x = 1;\n`; native exits 0 but emits only Identifier "l" and EOF at 1.
Output diff catches this silent miscompile (exit 1). The minimal independent
probe discovery-optional-method.a has no scanner stubs: native prints 0,
Node 11. Its trace prints `false false false` natively versus
`false true true` on Node for undefined checks on newText/start/length.
Missing optional numeric method arguments arrive as present zero values.

Controls: discovery-required-method.a prints 11 on both backends.
discovery-explicit-undefined-method.a, with the original optional signature
and explicit undefined arguments, prints 11 on both backends. This isolates omission
handling; it does not prove the integration conflict resolutions are sound.
The scratch driver with explicit undefined arguments emits the same six ASCII
tokens as Node (diff exit 0); an end+1 mutant is rejected (diff exit 1).
No production compiler change or tracked source adaptation is proposed here.
Evidence behind-optional-method-_, behind-required-method-_,
behind-explicit-undefined-method-*, and behind-capture-ascii-38.diff.

Further ordered discovery observations after the previous ten:

| Order | Scratch location                         | Observed diagnostic / behavior                                                                                                                                                             | Scratch-only bypass                                                                    |
| ----- | ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------- |
| 11    | scanner.ts:775:79, then 871:25           | stage 0 can't lower a function value taking boolean &#124; undefined yet                                                                                                                   | required Boolean arguments for five nested helpers; adjust scratch interface and calls |
| 12    | scanner.ts:699:32, 707:30                | stage 0 can't lower a BinaryExpression with a string and a number yet                                                                                                                      | five numeric-text concatenations become templates                                      |
| 13    | scanner.ts:781:15                        | stage 0 can't lower destructuring a string yet                                                                                                                                             | read scanIdentifierParts().length directly                                             |
| 14    | scanner.ts:1094:17                       | stage 0 can't lower a declaration directly in a case (wrap the case in a block) yet                                                                                                        | wrap eight scanner cases                                                               |
| 15    | scanner.ts:2053:25                       | stage 0 can't lower a first-class nested function reference from another nested function yet                                                                                               | omit scanRange callback's regexp-worker call                                           |
| 16    | scanner.ts:2099:21                       | same cross-nested NotYet, charCodeChecked call in scanDisjunction                                                                                                                          | stub whole regexp worker after retaining its body for this probe                       |
| 17    | core.ts:38:59                            | stage 0 can't lower a value of type T &#124; undefined yet                                                                                                                                 | omit remaining comment-directive append write                                          |
| 18    | scanner.ts:3269:138                      | stage 0 can't lower a PrefixUnaryExpression on a number yet                                                                                                                                | ++pos in an expression becomes pos += 1                                                |
| 19    | scanner.ts:558:18                        | stage 0 can't lower a function returning T yet                                                                                                                                             | remove three generic callback members from scratch Scanner/object                      |
| 20    | scanner.ts:565:9                         | Adamic 0.1 refuses Object.defineProperty; property descriptors can change the presence, type or access behavior of fields; Adamic fields have a fixed shape and are plain loads and stores | omit inactive debugging registration                                                   |
| 21    | scanner.ts:116:5                         | stage 0 can't lower a computed field name yet                                                                                                                                              | direct constructor key with KeywordSyntaxKind cast                                     |
| 22    | scanner.ts:188:46                        | stage 0 can't lower Object.entries on a shape not proven by a plain literal or its const binding yet                                                                                       | empty keyword Map                                                                      |
| 23    | scanner.ts:3513:67                       | stage 0 can't lower String as a value outside equality or typeof (overloaded calls and static properties need their own representation) yet                                                | select existing utf16EncodeAsStringFallback                                            |
| 24    | scanner.ts:3523:59                       | same Object.entries NotYet on inline Unicode alias literal                                                                                                                                 | empty alias Map                                                                        |
| 25    | scanner.ts:476:5                         | Refused onError, captured variable can be reached from what it holds (adamic/cycle-capable)                                                                                                | empty setOnError body                                                                  |
| 26    | generated native C                       | clang rejects 11 Boolean-to-adamic_object* diag argument conversions                                                                                                                       | private optional metadata parameters become Boolean                                    |
| 27    | scanner.ts:3547, isolated property probe | native exit 70: non-null assertion failed: undefined! is null or undefined; Node property control prints 0                                                                                 | replace scratch Script_Extensions initializer with empty Set                           |
| 28    | scanner.ts:3475 resetTokenState          | same loud undefined! panic after property bypass                                                                                                                                           | omit absent tokenValue reset assignment                                                |
| 29    | driver setText call                      | silent bounds miscompile described above                                                                                                                                                   | explicit undefined method arguments: ASCII control matches Node                        |

These are new lowering/runtime observations, not original checker census
counts. Owner candidates: closure/first-class generic cases nested-functions
and generic-maybe-undefined; numeric concatenation/static String and Array
constructors library; computed/entry shapes records-lowering; primitive
optional representation and missing method arguments compiler ABI; undefined
property initializer non-null-check; onError ownership/cycle analysis. None
of those candidates has been proven to close these observations. Latest
nested-functions 70be5ff adds witnesses/docs only, no lowering implementation
diff from integrated e7587d3. Library Error branch is still awaited.

Captured literal initializer control discovery-captured-literal.a passes on
both backends ([] and [source]); adaptation 58 remains retired. Object-field
initializer and reset assignment are separate from that successful local
initializer admission. Generic callback/regexp/body/metadata stubs change
semantics; this scratch executable is not the scanner proof. Initial missing
clang PATH and temporary stub-induced TS2322 diagnostics are excluded from
the blocker count. Full logs behind-capture-14 through -39.

A full-corpus stub run was cancelled: blanking error calls discarded a pos++
argument in the PrivateIdentifier path, so even Node lost progress. This is
a discovery-stub artifact, excluded from the compiler blocker list. Retained
a bounded log; no full-corpus stub comparison or native proof is claimed.

## October 7: discovery behind an untracked capture stub

**Found behind a stub. These are not validated adaptations or native proof.**
Compiler: scratch 32352a2 / scanner-latest-live-adamic. Driver: copied main.a
and token-names.a, adapted symlink points only at the scratch discovery tree
/workspace/scratch/scanner-behind-capture. The deliverable slice is unchanged.
Library owns Error as a value and captureStackTrace: upcoming
codex/library-error-value (unit 01a114a0), due 06:00 MDT; not yet merged/tested.
The host-node-types-land 69c71d5 loader and adaptation 40 are another owner's
work. Capture is removed only in scratch, never as a tracked adaptation.

Observed first diagnostics, in discovery order; all locations refer to scratch
slice files under src/compiler, not original upstream line numbers:

| Order | Location                                   | Exact diagnostic after stage 0 can't lower                                               | Scratch bypass used to reach the next                                    | Owner / census relation                                                                                                      |
| ----- | ------------------------------------------ | ---------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------- |
| 1     | debug.ts:13:15                             | throwing an Error that isn't made where it's thrown or caught by the catch around it yet | inline new Error at throw; remove local e                                | Error lowering; library / error-classes candidate, not verified                                                              |
| 2     | diagnosticInformationMap.generated.ts:6:64 | a field from a boolean &#124; undefined variable yet                                     | omit optional diagnostic metadata fields                                 | optional representation; census TS2375-related contract, new lowering finding                                                |
| 3     | utilities.ts:13:17                         | a function returning U &#124; undefined yet                                              | remove forEachEntry and return undefined from getNameOfScriptTarget      | generic optional return; generic-maybe-undefined 86ad3eec candidate, not verified                                            |
| 4     | utilities.ts:51:13                         | a declaration directly in a case (wrap the case in a block) yet                          | wrap the default case in braces                                          | switch lexical declarations; no closing branch demonstrated                                                                  |
| 5     | utilities.ts:65:22                         | new an Identifier yet                                                                    | stub parsePseudoBigInt to return its input                               | Uint16Array construction; library owner, no closure demonstrated                                                             |
| 6     | core.ts:106:20                             | new an Identifier yet                                                                    | stub levenshteinWithMax to return undefined                              | Array(length) construction; library-array candidate, not verified                                                            |
| 7     | scanner.ts:261:17                          | ?? whose sides have different types yet                                                  | four dense-index ?? Debug.fail guards become !                           | nullish coalescing / never representation; taste / non-null candidate, integrated tips do not close this occurrence          |
| 8     | scanner.ts:609:5                           | a function without a body yet                                                            | blank two nested error overload declarations, keep implementation        | overload declarations; nested-functions tip does not close this occurrence                                                   |
| 9     | scanner.ts:611:48                          | a function value with an optional parameter yet                                          | remove error implementation/reporting calls, suppress conflict callbacks | closure optional/default parameters; census a function inside a function (a closure), nested-functions tip does not close it |
| 10    | scanner.ts:775:79                          | a function value with an optional parameter yet                                          | not yet bypassed                                                         | checkForIdentifierStartAfterNumericLiteral isScientific?; same closure representation                                        |

The overload-removal stub additionally induced a method-signature-style Refused
at scanner.ts:1635:67: error taking number seen as number | undefined. Widening
errPos to number | undefined advanced to order 9. This is a stub-induced
signature change, not an independent claim about the original slice. Removing
only the five conflict callback arguments did not close order 9. An initial
empty-reporting stub spelled undefined as a statement and produced an Identifier
statement NotYet; corrected to empty blocks, excluded from the blocker count.

Discovery build commands: scanner-latest-live-adamic build SCRATCH_DRIVER/main.a
-o /tmp/scanner-behind-capture, each redirected to its own log. All listed builds
exit 1 before native emission. Logs are evidence/behind-capture-01 through
behind-capture-13. No executable, ownership check, token equality, baseline
validation or adaptation approval is claimed for this stub tree. Live branch
names were inspected; candidate owners above are inferences, not green probes.

## October 7: live feature refresh; native compiler blocker

Explicitly fetched feature heads: the configured ordinary origin fetch updates
only main. Earlier branch-tip observations below are historical. Live refs are
in evidence/native-live-feature-refs.json; scratch integration is
32352a2a46c2313eeeaf56a5ee4f9ebfaa36ccbb (never pushed).

Current profile selects 52-57, 59, 81, 82 and 85. Non-null bc9f5d7
closes 58: literal undefined! and captured tokenValue! controls compile and
match Node. Adaptation 58 is omitted, not silently applied. The original
textInitial! initialization still fails: probes/scanner-lazy-text.a compiles
but native exits 70, read before assignment: variable text in textInitial!.
Node prints [] then [source]. Therefore retain 57's text initialization and
setText(textInitial) rewrite. On non-null alone this exact probe stops earlier
at reading setText (nested-function dependency); the integrated runtime result
is the observed lazy-read failure. No feature-alone runtime result is claimed.

Numeric enum ec67b02 closes 80, 83, 84 and proposed 86. Those adaptations
are omitted; 86 has no delivered source edit. Proven predicates eef541e admits
Debug.assert syntax, but restoring it exposes the next lowering NotYet:
assert-unknown.a:1:17, stage 0 can't lower a value of type unknown yet.
Keep call-site adaptation 56. With it, checker diagnostics in slice files are
clear; lowering stops at debug.ts:12:14, stage 0 can't lower reading Error yet.
Minimal program probes/error-constructor-value.a reproduces it at 2:6.
Node prints captureStackTrace available. No compiler branch found for Error
constructor reflection; omitting capture breaks the stack-marker oracle.
A faithful source adaptation has not been found. This is the stopping point: no
native scanner executable, ownership traversal, or native token diff completed.

Current reduced profile: Node 509,014 tokens, 27,879,197 bytes, SHA256
c1a9f239790e158cc4471aa6c9273ff678cb32e5890b3d4c95e077ee90c61b0f.
Full baseline 106,367 passing, zero failures/pending/differences, 246.014s.
The end+1 mutant is rejected (diff exit 1); comparison control exit 0.
State mutants (callback start, JSX default, regexp key) all exit normally and
differ from Node controls. Evidence native-current-_, native-state-mutants.json,
native-lazy-text-_ and native-captured-marker-*.

## October 7: adaptation 85 guards function-body lexical locals

23 function-body var keywords become let, preserving declaration positions and
initializers. No nested-block or repeated var bindings; AST guard enforces it.
Creation state is declared before setText and scanner construction; regex state
before parsing calls. Full 84-86 baseline 106,367 pass, zero differences.
Census reason var; no branch for general var lowering found. A minimal var
function is Refused; its let control runs natively and matches Node output 1.
The nested-block mutant is rejected by the adaptation guard.

This is a proven known lowering limitation, not the first full-slice diagnostic:
full-slice syntax checking first reports scanner:2034:75 numeric regexp keys;
after closing that, module lowering stops at Debug's Error value before reaching
scanner locals. Do not read preemptive local-var handling as a completed lowering
or ownership traversal. Evidence native85-{scope-mutant,var-refusal,let-control}.

## October 7: adaptation 84 names the zero reset

The lone raw tokenFlags = 0 becomes TokenFlags.None. Both are numeric zero.
Census reason enum-flags, feature zero-assignment inference pending. Restoration
mutant caught at scanner:1864:22. Combined 84-86 suite: 106,367 pass, zero
failures/pending/differences, 252.427s; Node tokens match. The next syntax
refusal observed with lexical locals is scanner:2034:75, numeric code point
passed as CharacterCodes. Evidence native84-86-baseline-* and restoration ledger.

## October 7: adaptation 83 gives four zero branches flag provenance

Four private EscapeSequenceScanningFlags ternaries use String & ReportErrors
for zero. Disjoint bits prove zero; enum and all other expressions unchanged.
Census reason enum-flags; zero inference still missing at flag-enums tip.
Next exact refusal scanner:1864:22, tokenFlags = 0. Complete combined suite:
106,367 pass, zero differences/failures/pending, 230.719s. Node tokens match.
Evidence native83-next-blocker.log and native59-83-baseline-*.

## October 7: adaptation 82 forwards generic scanner callbacks

Three Scanner object properties have explicit generic forwarding arrows.
Public interface and original helpers unchanged. Merely spelling the interface
methods as properties still refused; wrappers close it. Census reason
method-signature-style; generic function widening pending. Next exact refusal:
scanner:949:48, EscapeSequenceScanningFlags.String combined with an unproven
numeric zero branch (enum-flags). Combined suite passes 106,367 tests with zero
differences; Node tokens match. Evidence native82-next-blocker.log.

## October 7: adaptation 81 preserves the JSX default while widening its type

reScanJsxToken parameter is boolean | undefined = true. Omitted/undefined
arguments still receive true; false stays false. The initial README incorrectly
assumed false and was corrected in a separate plan push before implementation.
Census reason method-signature-style; function widening pending.
Next exact refusal: scanner:558:9, function taking () => T seen as () => T,
for tryScan. Combined 59/80-83 baseline passes 106,367 tests without differences;
Node tokens match. Evidence native81-next-blocker.log.

## October 7: adaptation 80 makes the flag return type explicit

getNumericLiteralFlags's arrow now declares : TokenFlags; its AND expression
is unchanged. Census reason enum-flags, branch flag-enums inference gap.
Next exact refusal: scanner:538:9, Boolean parameter seen as Boolean | undefined
(method-signature-style) for reScanJsxToken. Complete 59/80-83 suite passes
106,367 tests with zero differences; Node tokens match. Evidence native80-*.

## October 7: adaptation 59 preserves legitimately missing regex operands

`let operand!: string` becomes `let operand: string | undefined`. Malformed
class-set inputs leave it absent; existing !operand tests handle that absence
and narrow before length/code-point reads. Plain string was rejected by TS2454
at both tests. Census reason: definite assignment assertions. Feature: lazy
initializer/definite-assignment checks. Node 509,014 tokens match; combined
59 and 80-83 baseline 106,367 pass, zero failures/pending/differences, 230.719s.
Next at this snapshot remains scanner:528:33 flag-return inference; its earlier
position in the refusal walk precedes operand. Evidence native59-83-*.

## October 7: adaptation 58 removes the initialization spelling blocker

Per updated instruction, text is now `var text: string;`; its first setText
still receives textInitial. tokenValue is `var tokenValue: string;`. The lazy
initializer feature 01a1130a will remove this adaptation. No eager value added.
Text's first write precedes every read; the intervening-read mutant holds that.
An early getTokenValue or speculation save can legitimately observe absence;
the token driver calls neither. Do not claim universal assignment-before-read
for tokenValue. Plain declarations pass checking, unlike undefined!:never.

Full upstream baseline: 106,367 pass, zero failures/pending/differences,
233.054 seconds. Node: all 509,014 tokens identical. Next actual refusal on
this path is scanner.ts:528:33, flag-return inference at getNumericLiteralFlags
(adamic/enum-flags); explicit TokenFlags return annotation closes it in a probe.
The plain nested operand probe instead produced TS2454 at two legitimate
undefined tests; adaptation 59 uses an optional type. Evidence native58-*.

## October 7: adaptation 57 validated; native still blocked

Actual text initialization rewrite: upstream scanner.ts:1034 becomes
`var text: string = undefined!;`; upstream:1058 becomes
`setText(textInitial, start, length);`. The intervening executable statements
only declare locals; comments mentioning text do not read it. setText assigns
`newText || ""` before scanner use. The later reset setText call is untouched.
The proof guard rejects a planted intervening read. Two optional languageVersion
comparisons now explicitly guard undefined. The shebang regex ! remains a
required check: the preceding test guarantees this non-global regex matches.
Census reason: non-null assertions. non-null-check 6ae58a0 closes required !
expressions, but not the uninitialized literal initializer semantics.

Refreshed unpushed scratch compiler includes main e8ba3d5, the four feature
tips, fallthrough, import cycles and non-null-check (integration c56dae76).
Checker gate has no slice diagnostics. Next actual syntax refusal, in order:
`scanner.ts:498:19: Adamic 0.1 refuses a definite assignment assertion !; remove ! and initialize it where it is declared or in the constructor, or type it T | undefined`.
This is tokenValue, census reason: definite assignment assertions. No available
branch for that syntax or initialization was found; only non-null-check exists.

Independent minimal initializer probe, on non-null-check alone and integration:
`let text: string = undefined!; text = "assigned before read"; console.log(text);`
returns `stage 0 can't lower a value of type never yet`. Node prints the assigned
value. Removing the initializer in a control compiles and prints the same
line; removing the assignment instead is caught by TS2454. The compiler needs
to treat literal undefined!/null! initializers as uninitialized declarations,
rather than lower them as ordinary never-valued expressions. The requested
exact scanner rewrite is retained. I did not replace it with the compiling
control spelling. I stopped here; definite-assignment admission, subsequent
lowering, ownership and native token comparison remain unfinished. Adaptations
58-59 were not made. No native/Node equivalence is claimed.

Validated actual 55-57 edits: full upstream suite 106,367 pass, zero failures,
pending or baseline differences (336.493 seconds, two workers); Node 509,014
tokens and SHA-256 c1a9f239790e158cc4471aa6c9273ff678cb32e5890b3d4c95e077ee90c61b0f.
The first adaptation-57 guard rejected comment text, so that attempt made no
edits; the corrected implementation and subsequent full retry are the evidence.
Logs: native57-{next-blocker,initializer-minimal,initializer-node,
initializer-control,early-read-mutant,intervening-read-mutant}.log;
feature refs: native57-feature-refs.json. Reproducers are in probes/.

Commands: scanner/run.sh OUT --tree SLICE --inputs FIXED --node-only;
stock upstream oracle/run.sh TREE OUT --workers 2; scratch adamic build
DRIVER -o OUT; oracle/node.mjs probes/uninitialized-non-null.a. Every test
writes a separate log. No compiler implementation was edited on this branch.
Toolchain remains prepared (setup total 96 seconds), nproc 5; the environment
file is /workspace/adamic-tools/env.sh. Pushes use only the own scanner branch.

## October 7: adaptation 56 closes the assertion predicate

Census reason: type predicates. Compiler feature: proven-predicates, admission
seam pending (remote still b4366a7). Eleven reached Debug.assert call sites
become direct Boolean guards with the same failure messages; only the now
unreached slice member is removed. No full-tree predicate contract is erased.
The required resultingToken narrowing and side-effectful regex escape test are
preserved. Exact next refusal on the earlier integrated compiler:
scanner.ts:291:12, non-null assertion !, in optional languageVersion comparison.

Node still matches 509,014 tokens. A real failing reScanQuestionToken call has
the same message; disabling its guard is caught by diff exit 1. Combined 55-57
upstream validation: 106,367 pass, zero failures/pending/baseline differences,
336.493 seconds, two workers. Evidence: native56-57-baseline-{report.json,tests.log},
native56-{next-blocker,assert-failure,assert-mutant}.log.

The initial overlapping baseline attempt lost a worker without diagnostics;
it is not a pass. The container reported an OOM kill, but attribution was not
proven. The isolated two-worker retry above completed the full suite.

## October 7: adaptation 55 closes function widening

Fetched first: no function-widening branch. Per compiler update none lands
before noon. Merged origin/main e8ba3d5 into this delivery branch without
rebasing. Adaptation 55 changes three reached Debug stack marker parameter
types from AnyFunction to {}, preserving every runtime statement and marker
identity. Census reason: method-signature-style. Compiler feature: function
widening, pending; temporary adaptation 55 closes this refusal.

Node: all 509,014 tokens byte-identical; planted token-end offset caught by
diff exit 1. Stack marker mutant caught with "marker was not preserved".
Full upstream baseline: 106,367 pass, zero failures/pending/differences.
Evidence: native55-baseline-report.json, native55-next-blocker.log and
native55-stack-marker{,-mutant}.log in evidence/.

Next actual refusal: debug.ts:18:133, assertion predicate
(adamic/no-type-predicate). proven-predicates remote remains b4366a7;
the promised 01a1143b admission seam is not yet available on that branch.
Plans 56 and 57 have already been pushed, before implementation.

## October 7: final refreshed feature probe and stopping point

Refreshed and merged the four current tips in the **unpushed** scratch branch:
taste `cabb7f1`, flag enums `246ecc0`, namespaces `39c3eca`, nested functions
`59fe216`. Fallthrough `5f77d33` and import cycles `6b17636` are also present.
Scratch conflicts retained already integrated feature implementations where
branches overlapped; scratch compiler changes are never part of this delivery.
Feature hashes and scratch head: [member-final-feature-refs.json](evidence/member-final-feature-refs.json).
The raw slice still has eleven checker diagnostics. The validated adapted
slice clears the checker and still refuses Debug.fail's `stackCrawlMark || fail`
function widening at debug.ts:13:67. Exact final logs:
[member-latest-raw.log](evidence/member-latest-raw.log) and
[member-latest-revised.log](evidence/member-latest-revised.log).

Candidate branches inspected, not merged: proven-predicates `b4366a7` retains
the blanket type-predicate syntax refusal; its admission seam is not wired.
non-null-check `6ae58a0` admits `!` using a nullish panic, which does not close
the scanner's valid undefined comparisons or omitted initial text with Node's
semantics. Applying it blindly would create a native/Node disagreement.
Optional adaptation 20 now has a newer fix at b7e379e; this proof deliberately
retains the requested 10+50 input and the independently validated slice-only
private-diag repair, without accepting any API snapshot differences.

I stopped before a native executable. The actual tracked-path blocker is
function widening in failure-stack capture. Untracked probes reached, in order,
the assertion predicate, languageVersion non-null assertion, shebang non-null
assertion, shebang indexed-read checker diagnostic, and textInitial non-null
assertion. Those probes are not validated adaptations. I did not complete the
remaining lowering/ownership sequence or a one-feature-only matrix beyond
main-plus-fallthrough. The Node scanner slice proof and omission mutant are
complete; the requested native deadline is not yet fulfilled by this branch.

All pushes are to codex/stage3-scanner-proof, without force. No main push,
rebasing of pushed history, PR, production compiler edit or other worker's
fixture change occurred. Final syntax, byte-span audit, idempotence and git
whitespace checks pass. Toolchain is the already prepared Go 1.27.1 / clang
20.1.8 / Node 24.19.0 environment, nproc 5 (original setup total 96 seconds).

## October 7: corrected adaptations pass the full baseline

Adaptations 52, 53 and 54 pass the unfiltered stage 3 baseline: **106,367
passing, zero failing, zero pending, zero baseline differences**. Install,
build and tests exit 0; total 259.105 seconds. No changed snapshots accepted.
The generic undefined-entry regression and public API snapshot changes from
the earlier attempt are fixed. Node still matches all 509,014 tokens. See
[member-baseline-revised-report.json](evidence/member-baseline-revised-report.json)
and [member-baseline-revised-tests.log](evidence/member-baseline-revised-tests.log).

The current tracked slice still stops at Debug.fail function widening
(method-signature-style). Untracked probes omit V8 stack capture and the
assertion contract only to discover subsequent diagnostics. After guarding
both languageVersion comparisons and the shebang regex result, the next is:
`scanner.ts:483:16: Adamic 0.1 refuses the non-null assertion !; write ?? panic('why it can't be missing'), or narrow and handle the missing case`.
This is `var text = textInitial!`, where omitted initial text is a supported
createScanner input. Census reason: `the non-null assertion !`. There is no
validated native executable. Do not confuse the successful Node slice proof
with native execution.

Independent verifier passes 91 source spans and rejects the declaration
omission mutant. Restoring private diag's return annotation is caught by
TS2375. Clearing the Unicode table is caught by the explicit indexed-read
guard. Off-by-one token end and declaration omission remain caught by the
Node comparison/ReferenceError checks. Source closure and full declaration
ledger are in stage3/slice/evidence/member-scanner-{closure,manifest}.json.

## October 7: shebang optional read needs an explicit bound

Replacing the regex assertion with optional indexed access in the untracked
probe returns to the checker gate:
`scanner.ts:434:17: TS18048: 'shebang' is possibly 'undefined'`.
Census reason: unchecked indexed reads. The subsequent shebang.length needs
the regex match and its first element to be proven present. A successful regex
match is guaranteed by this function's initial #! test, but the checker does
not derive that regex fact. No closing feature branch demonstrated.

## October 7: comparison-preserving languageVersion guard, next non-null site

In the untracked probe, replace the two `languageVersion! >= ES2015`
comparisons with `languageVersion !== undefined && languageVersion >= ES2015`.
Undefined still selects the older Unicode map. Next exact refusal:
`scanner.ts:433:21: Adamic 0.1 refuses the non-null assertion !; write ?? panic('why it can't be missing'), or narrow and handle the missing case`.
This is shebangTriviaRegex.exec(text)![0]. Census reason: `the non-null assertion !`.
No demonstrated closing feature branch. This probe has not been tracked as
an adaptation or presented as a native token proof.

Count correction: the raw slice has 89 declarations (39 function declarations,
22 variable statements, 12 enums, nine interfaces, seven type aliases) and
**two** namespace-wrapper spans, not four. Total remains 91 copied spans,
7,127 lines and eight files. Original counts of 87 plus four were a reporting
error. The final manifest and independent byte verifier use the correct counts.

## October 7: full baseline rejects the first checker adaptations

Full unfiltered baseline: 106,312 passing, 55 failing, zero pending, seven
baseline differences. Install/build pass. Tests exit 1 in 232.685 seconds.
Adaptation 52's guarded generic forEach rejects legitimate undefined entries
in other compiler users. Adaptation 53's explicit undefined unions alter the
public API declaration snapshot. These are adaptation regressions, not a
native silent miscompile; no native executable was produced. The slice token
oracle passed, demonstrating that it alone did not cover these cases.

The revised README-only plans are pushed before corrective implementation:
use entries iteration for forEach without rejecting undefined values; infer
private diag's actual return type and keep the public interface unchanged.
Neither first version is approved by the baseline. Full details are in
[member-baseline-first-report.json](evidence/member-baseline-first-report.json).

## October 7: removing the assertion contract exposes non-null assertions

In the same untracked diagnostic copy, changing only `asserts expression` to
`void` leaves the checker clear and reaches:
`scanner.ts:291:12: Adamic 0.1 refuses the non-null assertion !; write ?? panic('why it can't be missing'), or narrow and handle the missing case`.
This is `languageVersion! >= ScriptTarget.ES2015`. Census reason:
`the non-null assertion !`. No closing feature branch was demonstrated. Undefined
languageVersion is legitimate here: JavaScript's comparison is false and selects
the older Unicode map. Replacing it with a panic would change that behavior.

Other non-null uses in the reached scanner include textInitial!, regex exec,
codePointAt, and the intentional assignment `tokenValue = undefined!`. They
are not interchangeable checked-read repairs. In particular, blindly replacing
undefined! with an empty string would change observable scanner state. These
remain unadapted; the scratch assertion-contract and V8 omissions are not
included in the tracked adaptations. No native binary exists yet.

## October 7: scratch omission of V8 capture exposes assertion contract

An untracked scratch copy removes only the captureStackTrace if-block from
Debug.fail after removing debugger. Next exact refusal:
`debug.ts:15:142: Adamic 0.1 refuses a type predicate; narrow where you use it, with ===, typeof or instanceof (adamic/no-type-predicate)`.
This is Debug.assert's `asserts expression` return contract. Census reason:
`a type predicate`. No demonstrated closing feature branch. The V8 block
omission is a diagnostic probe only; no adaptation drops failure-stack behavior
on the deliverable branch. No assertion predicate rewrite is authorized by
adaptation 54's published plan, so it has not been made there.

## October 7: debugger removed, function widening is next

Temporary 54 removes only debugger from the reached Debug.fail member. Next:
`debug.ts:13:67: Adamic 0.1 refuses a function taking string | undefined seen as one taking never[] (tsc relates a method's parameters both ways), so it can be handed what it can't take; write the method as a property holding a function (handle: (animal: Animal) => void), which tsc checks one way, or take the wider type in the method (method-signature-style)`.
This is the `stackCrawlMark || fail` value passed to V8's captureStackTrace.
Census reason: method-signature-style. No demonstrated closing feature branch.
Removing this failure-stack-only registration is a scratch probe, not yet a
validated adaptation. The scanner calls Debug.assert/assertEqual without any
stack crawl mark or verbose callback; it never calls formatEnum. Successful
tokenization does not exercise assertion failure stack formatting.

## October 7: import cycles closed, next refusal is debugger

After integrating `codex/import-cycles` at `6b17636` into the unpushed scratch
compiler, the cycle refusal closes. The next exact diagnostic is:
`debug.ts:10:9: Adamic 0.1 refuses debugger; remove it`.
Census reason: debugger. No closing feature branch was found. Temporary 54's
slice-only plan is published with this blocker before implementation. It
covers only the reached Debug.fail member and first removes debugger. V8's
captureStackTrace and type contracts remain separate probes, not assumed fixed.

## October 7: checker clear in the adapted slice, first lowering blocker

Main plus fallthrough alone removes ten TS7029 findings (34 to 24). Newest
four-feature tips plus fallthrough leave eleven checker findings. Adaptations
52 and 53, planned and pushed at `21cad99` before edits, remove those eleven.
Adapted Node output still matches every byte of the 509,014-token full-tree
oracle. Both scripts require slice.json and reject full-tree application.
Full baseline validation is pending; these scripts are provisional probes.

First lowering refusal, exactly:
`core.ts:1:1: Adamic 0.1 refuses an import cycle; move what both modules need into a third that neither imports`.
Census reason: module cycles. Closing feature: `codex/import-cycles`, remote
`6b17636`, now being fetched. This is the type import from Debug back to core's
AnyFunction plus core's value import of Debug. Node initialization passes.
Logs: [member-first-lowering.log](evidence/member-first-lowering.log),
[member-current-checker.log](evidence/member-current-checker.log), and
[member-fallthrough-only.log](evidence/member-fallthrough-only.log).

Scanner omission mutant completed: delete the reached
unicodeESNextIdentifierStart declaration. Node exits 1 with ReferenceError
at isUnicodeIdentifierStart during scanIdentifier; the unmutated control exits
0 and matches the full token oracle. See stage3/slice/evidence/scanner-omission.stderr.

## October 7: namespace member slice is green on Node

Commit `c4e011f` gathers namespace members independently. Eight source files,
89 declarations and two original namespace-wrapper spans, 7,127 copied-span
lines. All spans match source bytes. Node prints exactly 509,014 tokens, with
empty diff against the full-tree oracle and SHA-256
`c1a9f239790e158cc4471aa6c9273ff678cb32e5890b3d4c95e077ee90c61b0f`.
Debug initialization no longer fails. Debug reaches only isDebugging, fail,
assert and assertEqual; no enum formatter or registration member is needed.

Current-main checker and prior four-feature scratch checker stop before
lowering. Ordered diagnostics are [member-main-checker.json](evidence/member-main-checker.json)
and [member-features-checker.json](evidence/member-features-checker.json).
The latter has 21 findings: bounded indexed reads / TS2532 and generic indexed
reads / TS2345, exact optional declarations / TS2375, and intentional switch
fallthrough / TS7029. Main additionally rejects enums and namespaces / TS1294.
Closing branches: flag-enums and namespaces-tsc for TS1294;
fallthrough-and-implicit-returns for TS7029. Indexed reads and exact optional
properties have no demonstrated closing feature in this probe.

The remote fallthrough feature now exists at `5f77d33`; current main is
`e011f8f`. A main-plus-fallthrough-only scratch compiler is being built before
any adaptation decision. Earlier whole-namespace failure reports below are
superseded for the member slice, but remain historical evidence.

## October 7: declaration slice, latest observation

The checker-driven tool is in `stage3/slice/` and was pushed independently at
`b7dda00` before this follow-up evidence. Final extraction from adaptations 10
and 50, excluding 20, reaches **4,437 declaration/export records, 190,148
copied-span lines, 78 files**. Every copied span passes byte comparison against
its source. Counts include whole namespaces and module export facades.

Ordered observations:

1. Whole `Debug` in `src/compiler/debug.ts` contains `(ts as any)[enumName]`.
   This reaches the namespace barrel and all exported declarations. Keeping
   top-level namespaces whole defeats the intended small scanner slice. No
   compiler feature branch fixes this gathering-granularity issue. Namespace
   member gathering requires clarification; it is not implemented.
2. Node fails before emitting tokens: `src/compiler/binder.ts` creates the
   binder at module initialization, reaching `createFlowNode` and reading
   `Debug.attachFlowNodeDebugInfo` while `Debug` is undefined. The stack's line
   180 is in emitted JavaScript, not an upstream TypeScript location. Census
   category: module cycles / value read at load time. The existing cycle work
   refuses load-time reads; it does not close this new import-order problem.
   This is an oracle failure, not an observed Adamic refusal.
3. Main stops at the checker gate. The four-feature scratch compiler also
   stops, with **2,652 slice-file diagnostics**. Exact returned order and slice
   TypeScript locations are in [slice-feature-checker.json](evidence/slice-feature-checker.json).
   First: `binder.ts:1134:13`, TS2322, `FlowNode | undefined` is not assignable
   to `FlowNode`. This is strict optionality, with no demonstrated closing
   feature branch. TS7030 and TS7029 remain enabled; their proposed closing
   branch is `codex/fallthrough-and-implicit-returns`. Enum TS1294 on main is
   covered by `codex/flag-enums`. Other diagnostics have not been individually
   attributed to census reasons or closing branches.

No slice token stream exists to compare with the full-tree 509,014-token
oracle. No lowering was reached; no ordered Refused/NotYet sequence is claimed.
I did not run the one-feature-at-a-time matrix for this slice or repair the
remaining checker gate. The checked-in diagnostic list is checker evidence,
not a complete feature blocker census.

Mutant: deleting reached `compareComparableValues` from a smaller `compareValues`
slice causes Node `ReferenceError: compareComparableValues is not defined`.
Control output is four lines: -1, 1, 0, -1. This proves declaration omission is
observable for that entry; the scanner-specific omission mutant remains undone
because the scanner control already fails initialization.

No new temporary slice adaptations are planned or implemented in this update.
Previous full-tree adaptation 50 is used only as the requested input baseline;
51 remains deferred. Any future adaptation 50-59 must have its slice-only plan
pushed before implementation. No broad namespace or cycle rewrite was made.

## October 7: full baseline complete, latest result

Temporary 50 passes the unfiltered stage 3 baseline: **106,367 passing, zero
failing, zero pending, zero baseline differences**, total 347.707 seconds.
Install, build and tests all exited 0; tests took 318.641 seconds. See
[baseline50-report.json](evidence/baseline50-report.json) and the adjacent phase
logs. The fresh-tree driver path also ran apply (excluding adaptation 20), Node,
the comparison control, the end mutant and the native build. Node and the
mutant check passed; native build exited 1 with the same 2,652 diagnostics.
[fresh-report.json](evidence/fresh-report.json) records that failure explicitly.

Harness syntax and evidence ordering/count audits pass. `git diff --check`
passes. No native scanner execution occurred.

## October 7: after temporary 50, newest observation

**Stopped at the checker gate. This is not an exhaustive ordered Refused/NotYet
list.** The integrated scratch compiler returns 2,652 checker diagnostics after
temporary 50, down from 2,654 before it. No scanner corpus entry reaches lowering.
All diagnostics, their complete message chains, locations, census code, and
feature attribution are in [after50-checker.json](evidence/after50-checker.json),
numbered in the exact returned order. The first remains:

`src/compiler/binder.ts:1109:17: TS2412: Type 'undefined' is not assignable to type 'FlowNode' with 'exactOptionalPropertyTypes: true'.`

I did not successively repair the remaining 2,652 checker findings, and therefore
did not discover the complete lowering/ownership blocker sequence. Safely
repairing optionality, indexed-read density, generic contracts, and all other
compiler files is beyond this run. These are not interchangeable mechanical
edits. No checker option was weakened, no checker-rejected program was passed
to lowering, and no production compiler change is on the deliverable branch.

Temporary 50 inserts only explicit `return undefined;` into getShebang and
scanIdentifier in scanner.ts. Both original scanner TS7030 findings disappear.
The same scanner outputs 509,014 token lines on the fixed pre-edit corpus,
byte for byte identical to the Node control. Removing only getShebang's added
return in scratch brings back scanner.ts:966:43 TS7030. Reapplying the adapter
reports zero files and zero returns changed.

The required README-only plan was committed and pushed as
`586caf413c8235facd82c9aa63d8c19314fd1029` before either adapter script was written.
Temporary 51 is **deferred**: its runnable placeholder edits no source and reports
that all 13 scanner fallthroughs still require review. It is not a completed
adaptation or a claim of baseline validation for a fallthrough rewrite.

The completed unfiltered stage 3 oracle result is recorded at the top.

## October 7: adaptation 10 and integrated features

[before50-checker.json](evidence/before50-checker.json) retains the 2,654 diagnostics
from the same driver with adaptation 10 only and regenerated diagnostics. An
earlier direct scanner entry saw 2,655 because apply generates diagnostics before
adaptation 10 edits its generator. The runner now regenerates that owned output,
removing the generated-file TS1484; this is upstream generation, not a temporary
source rewrite. Adaptation 20 was excluded after the user's instruction; the
initial adaptation-20 experiment is not used as the delivered proof.

The Node oracle passed on all 81 files: 78 TypeScript sources, including generated
diagnostics, plus diagnosticMessages.json, diagnosticMessages.generated.json and
tsconfig.json. It printed 509,014 token lines. Native compilation exited 1 at the
checker gate. The copied comparison control passed diff (exit 0). Incrementing
only the first Node token's end from 76 to 77 failed that same diff (exit 1):

```text
-ExportKeyword  0  70  76  1  "export"
+ExportKeyword  0  70  77  1  "export"
```

The actual output uses tabs. Full catch:
[end-mutant.diff](evidence/end-mutant.diff). This is comparison sensitivity,
not a native correctness claim. Token output byte counts and SHA256s are in
[token-equivalence.json](evidence/token-equivalence.json).

## Scratch compiler and feature coverage

Started from origin/main `ef3d907ecdc4c771b016f7d9c52372def057a340` on
codex/stage3-scanner-proof. Feature changes were merged only into
`scratch/scanner-proof`, never pushed. The four fetched feature tips were:

| Feature                   | Fetched commit                             |
| ------------------------- | ------------------------------------------ |
| codex/taste-not-soundness | `aa896b5d5ccc82210184fd01b8fe4d0ce0730a50` |
| codex/flag-enums          | `f7d62772fa8e52fcfae754e047ceb66dba88b782` |
| codex/namespaces-tsc      | `ce8a2acf14e420a9c82345236845a377cd4c7a50` |
| codex/nested-functions    | `b15216dabf65ffaa7152f6e64709b7b062ea01a9` |

Scratch merged them in that order. Enum conflicts retained main's nominal and
accessor checks plus enum checks. Namespace conflicts retained flag-enum
validation and added namespace traversal/parameter properties. Nested-function
conflicts retained namespace-qualified calls and added recursive sibling calls
and captured-binding checks. Scratch head after merges:
`606698b` (these resolutions are not proposed compiler patches).

The shared cohere submodule required `go build -buildvcs=false`. The integrated
compiler build passed. No full feature-integration gate was run; its scanner
checker observations establish only the measured gate.

These are **source candidates**, not encountered Refused/NotYet observations.
The locations remain in stage3/census/data/sites.json, read in full and filtered
by the resolved closure. The feature column identifies the intended owner,
not proof that every real usage already compiles:

| Census reason                            | Closure sites | Intended closing feature                                                     |
| ---------------------------------------- | ------------: | ---------------------------------------------------------------------------- |
| an ExportDeclaration                     |            77 | codex/taste-not-soundness; export-star barrels still need module integration |
| enum                                     |           164 | codex/flag-enums; individual enum shapes may still block                     |
| non-boolean control condition            |          6697 | codex/taste-not-soundness                                                    |
| type assertion sites                     |          6231 | No closing feature established in this run                                   |
| a function inside a function (a closure) |          5574 | codex/nested-functions; capture/generic cases remain to be encountered       |
| the non-null assertion !                 |          1123 | No closing feature established in this run                                   |
|                                          |               | =                                                                            | 110 | codex/taste-not-soundness |
| a type predicate                         |           651 | No closing feature established in this run                                   |
| explicit any                             |           210 | No closing feature established in this run                                   |
| a namespace                              |            11 | codex/namespaces-tsc; its documented unsupported shapes remain               |
| in                                       |            10 | No closing feature established in this run                                   |
| the void operator                        |            15 | codex/taste-not-soundness                                                    |
| the comma operator                       |            47 | codex/taste-not-soundness                                                    |
| yield (generators)                       |            16 | No closing feature established in this run                                   |
| a label                                  |            10 | codex/taste-not-soundness                                                    |
| an index signature                       |            11 | records feature, not one of the four merged branches                         |
| a spread after the first field           |            17 | No closing feature established in this run                                   |
| Record<string, T>                        |             5 | records feature, not one of the four merged branches                         |
| delete                                   |             2 | No closing feature established in this run                                   |
| debugger                                 |             1 | No closing feature established in this run                                   |
| a definite assignment assertion !        |            12 | No closing feature established in this run                                   |
| &&=                                      |             1 | codex/taste-not-soundness                                                    |

Module cycles are a separate unresolved integration requirement. The merged
`internal/lower/lowering_modules.go` still returns Refused "an import cycle" at its DFS
back edge. That is an inspected implementation fact, not an observed scanner
lowering result. None of the four fetched branches closes it. The Node direct
scanner-root experiment also observed a real ESM load-time value read in
parser.ts (`textToKeywordObj`), so simply dropping cycle refusal would not prove
initialization correct.

## TS7030 and TS7029 while both options stay on

Before temporary 50 there are 252 TS7030 and 83 TS7029 findings in this closure.
After it there are 250 and 83. Intended closing feature for both:
`codex/fallthrough-and-implicit-returns`. It was not part of the requested four
feature merges. NoImplicitReturns and NoFallthroughCasesInSwitch remained true.
The scanner-local observations before edits, in returned diagnostic order:

| Location                        | Census reason | Temporary plan  |
| ------------------------------- | ------------- | --------------- |
| src/compiler/scanner.ts:1553:13 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:1563:13 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:1686:13 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:2133:17 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:2425:14 | TS7030        | 50, implemented |
| src/compiler/scanner.ts:2765:21 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:2838:21 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:2907:17 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:3300:17 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:3480:17 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:3861:13 | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:444:13  | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:651:13  | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:845:13  | TS7029        | 51, deferred    |
| src/compiler/scanner.ts:966:43  | TS7030        | 50, implemented |

Every remaining location across the closure is retained in the ordered checker
JSON, including all full chains and the closing-feature field. Optional-property
codes point at the excluded adaptation-20 branch as a partial prerequisite;
other code buckets have no closing feature established by this run.

## Whole source import closure

Resolved from the adapted scanner.ts with stock TypeScript 6.0.3's resolver.
Includes source imports and re-exports, including type-only module requests;
excludes ambient standard-library and Node declaration files from the source
ownership list. There are 78 source files and 164 edges, all retained with
locations in [adaptation10-closure.json](evidence/adaptation10-closure.json).
The graph reaches all compiler sources through `_namespaces/ts.ts`, so the
scanner and parser source closures overlap. This run edits scanner.ts only.
There is no disjoint "rest of compiler" source closure for the parser worker.

- src/compiler/_namespaces/ts.moduleSpecifiers.ts
- src/compiler/_namespaces/ts.performance.ts
- src/compiler/_namespaces/ts.ts
- src/compiler/binder.ts
- src/compiler/builder.ts
- src/compiler/builderPublic.ts
- src/compiler/builderState.ts
- src/compiler/builderStatePublic.ts
- src/compiler/checker.ts
- src/compiler/commandLineParser.ts
- src/compiler/core.ts
- src/compiler/corePublic.ts
- src/compiler/debug.ts
- src/compiler/diagnosticInformationMap.generated.ts
- src/compiler/emitter.ts
- src/compiler/executeCommandLine.ts
- src/compiler/expressionToTypeNode.ts
- src/compiler/factory/baseNodeFactory.ts
- src/compiler/factory/emitHelpers.ts
- src/compiler/factory/emitNode.ts
- src/compiler/factory/nodeChildren.ts
- src/compiler/factory/nodeConverters.ts
- src/compiler/factory/nodeFactory.ts
- src/compiler/factory/nodeTests.ts
- src/compiler/factory/parenthesizerRules.ts
- src/compiler/factory/utilities.ts
- src/compiler/factory/utilitiesPublic.ts
- src/compiler/moduleNameResolver.ts
- src/compiler/moduleSpecifiers.ts
- src/compiler/parser.ts
- src/compiler/path.ts
- src/compiler/performance.ts
- src/compiler/performanceCore.ts
- src/compiler/program.ts
- src/compiler/programDiagnostics.ts
- src/compiler/resolutionCache.ts
- src/compiler/scanner.ts
- src/compiler/semver.ts
- src/compiler/sourcemap.ts
- src/compiler/symbolWalker.ts
- src/compiler/sys.ts
- src/compiler/tracing.ts
- src/compiler/transformer.ts
- src/compiler/transformers/classFields.ts
- src/compiler/transformers/classThis.ts
- src/compiler/transformers/declarations.ts
- src/compiler/transformers/declarations/diagnostics.ts
- src/compiler/transformers/destructuring.ts
- src/compiler/transformers/es2015.ts
- src/compiler/transformers/es2016.ts
- src/compiler/transformers/es2017.ts
- src/compiler/transformers/es2018.ts
- src/compiler/transformers/es2019.ts
- src/compiler/transformers/es2020.ts
- src/compiler/transformers/es2021.ts
- src/compiler/transformers/esDecorators.ts
- src/compiler/transformers/esnext.ts
- src/compiler/transformers/generators.ts
- src/compiler/transformers/jsx.ts
- src/compiler/transformers/legacyDecorators.ts
- src/compiler/transformers/module/esnextAnd2015.ts
- src/compiler/transformers/module/impliedNodeFormatDependent.ts
- src/compiler/transformers/module/module.ts
- src/compiler/transformers/module/system.ts
- src/compiler/transformers/namedEvaluation.ts
- src/compiler/transformers/taggedTemplate.ts
- src/compiler/transformers/ts.ts
- src/compiler/transformers/typeSerializer.ts
- src/compiler/transformers/utilities.ts
- src/compiler/tsbuild.ts
- src/compiler/tsbuildPublic.ts
- src/compiler/types.ts
- src/compiler/utilities.ts
- src/compiler/utilitiesPublic.ts
- src/compiler/visitorPublic.ts
- src/compiler/watch.ts
- src/compiler/watchPublic.ts
- src/compiler/watchUtilities.ts

## Reproduction and limits

Read CLAUDE.md, README.md, docs/0.1.md, docs/memory.md, the complete census REPORT
and stage3 README before edits. Read the census module edges/cycles, sites,
diagnostics, file inventories, string lookups and shape additions in full.
Setup log is retained; Go 1.27.1, clang 20.1.8, Node 24.19.0, all tool readiness
phases 0 seconds, build cache warmup/total 96 seconds, nproc 5, cgroup quota 4.

All command output was saved to files. Main measurements:

```sh
# From the integrated scratch checkout; compiler changes remain unpushed.
source /workspace/adamic-tools/env.sh
go build -buildvcs=false -o /workspace/scratch/scanner-adamic ./cmd/adamic
# From the deliverable checkout; --tree came from apply with adaptation 20 excluded.
stage3/drivers/scanner/run.sh /workspace/scratch/scanner-run10-final --tree /workspace/scratch/scanner-adapted10 --compiler /workspace/scratch/scanner-adamic
stage3/drivers/scanner/run.sh /workspace/scratch/scanner-run50 --tree /workspace/scratch/scanner-adapted50 --inputs /workspace/scratch/scanner-adapted10 --node-only
# From the scratch checkout; no filter, default runners, four workers.
stage3/oracle/run.sh /workspace/scratch/scanner-adapted50 /workspace/scratch/scanner-baseline50
```

The fixed input tree was still pre-edit when scanner-run50 ran. It was modified
only afterward for the native checker and return-removal mutant probes.

Not covered: a native scanner execution, native/Node equality, parser-driven
rescanning, the exhaustive ordered Refused/NotYet traversal, all 13 intentional
fallthrough source rewrites, or the complete uncached Adamic gate. No silent
miscompile was observed; checking prevented native compilation.
