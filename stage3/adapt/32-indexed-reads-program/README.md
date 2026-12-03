# Required indexed reads in the program partition

Some records this page links were removed Dec 3 as dead evidence; they are in git history at stage3/adapt/32-indexed-reads-program/proof/directory-exists/, stage3/adapt/32-indexed-reads-program/proof/maybebind/, stage3/adapt/32-indexed-reads-program/proof/method-restoration/.

## maybeBind owner fold, task kpp0f8s

The [continuation on main 12fec995](proof/maybebind/continuation/README.md)
uses amended 99x at 5fa773b7 and supersedes the earlier composition stop below.
The twelve source rewrites and their pins are unchanged.
All requested checks are now recorded: both fresh full applies and all 81
replay outcomes pass on main 12fec995; the whole lane and all 398 shards pass,
with each bounded piece committed and pushed. CW051 confirms watch.ts:855:19
for all three units with 99x 5fa773b7. Packed receipts and the final summary
are in the continuation linked above.

Adamic's stage 3 ruling (a) on task kpp0f8s spells maybeBind(X, X.m) as
X.m?.bind(X) when X is one identifier. Under the owner-pin rule, the twelve
watch.ts sites in createCompilerHostFromProgramHost and createProgramHost
belong to 32. These twelve edits are JavaScript-changing. The existing
indexed-read and declaration edits retain their JavaScript-identical contract.
maybebind-sites.json is the exact twelve-site ledger; coordinates document the
upstream source and never act as edit offsets.

maybebind.cjs resolves the callee to core.ts's maybeBind with stock 6.0.3's type
checker, requires exactly two arguments, and requires an identifier receiver
and a non-optional property access on that same symbol. It recognizes only the
ledgered expressions in those exact two top-level owners. The original runtime
hashes and their runtimeAfterSha256 companions in public-host-guards.json accept
each complete owner before or after, rejecting a half-adapted owner before any
write. The helper and all other runtime pins retain their original identities.

Each slot still holds a bound method or undefined. The environment-variable
fallback retains its original position. No property is omitted, and public key
presence and callable variance proofs remain true. The proof wording in
public-host-sites.json, resumed-resolved.json and resumed-watch/README.md now
names optional binding directly. Historical measurement receipts are retained
as historical evidence, not represented as reruns of this fold.

maybebind-compare.cjs checks all nine emitted products, canonicalizing exactly
the twelve owner/member expressions and their introduced temporaries. Remaining
renamed generated bindings and binder helpers are mapped by checker symbols;
each mapping must have equal occurrence counts and no string/property spelling
or name read that observes either spelling. The complete normalized ASTs must
then agree. The independent per-file verify.cjs permits only the twelve source
rewrites before checking the existing JavaScript-identical edits.

The historical run at 997331ef1 stopped after checks 1 through 5 because the
then-unamended 99x adapter required these twelve watch calls to remain. Its
receipts and stopping report are retained in [the historical proof](proof/maybebind/README.md).
The continuation above completes the requested checks with amended 99x.

## Current directoryProbablyExists correction, task b5w3ycg

Composition status: PASS on the measured base below. Adaptation 91's unrelated
whole-file pin initially rejected this declaration change. Its pins now cover
createNodeFactory and setObjectAllocator only; its other checks and Node
witnesses are preserved. No separate 99k adapter is present. The earlier census
was intentionally stopped on the user's instruction, not for memory.

The November 4 ruling replaces the fifteen local helper casts with one truthful
internal declaration in utilities.ts. Adaptation 32 itself now owns that parameter
change. There is no separate 99k adaptation. The helper's unchanged presence test
already accepts an explicitly undefined directoryExists property.

`directory-exists.cjs` changes only
`host: { directoryExists?: (directoryName: string) => boolean; }` to
`host: { directoryExists?: ((directoryName: string) => boolean) | undefined; }`.
It parses stock TypeScript 6.0.3, pins the helper function's before/after text
hashes, preserves its internal tag and runtime body, and compares emitted
JavaScript with comments both kept and removed before proposing the edit.
The utility file is a declaration-only exception to this partition's indexed-read
inventory. All existing indexed-read and other owner sites remain unchanged.

The fifteen `bare-helper-call` rows in public-host-sites.json retain the exact
callee, arguments, named function ancestry and occurrence counts. They insert
nothing and reject any cast or changed call spelling. All 27 files are planned
before writes; the declaration and calls are idempotent. verify.cjs now checks
both comment settings for all 27 files. Historical resumed-watch measurements
below retain their original dates and results; their call-view decision is
explicitly superseded, not a current contract.

Current proof commands, with the real pre-32, legacy-32-after and corrected-32-after
snapshots from full apply's `refs/stage3/32-indexed-reads-program-{before,after}`:

```sh
export NODE_PATH="$PWD/stage3/api/node_modules"
unit=stage3/adapt/32-indexed-reads-program
node "$unit/verify.cjs" PRE_32_TREE CORRECTED_32_TREE > verify.log 2>&1
node "$unit/directory-exists-contract.cjs" PRE_32_TREE LEGACY_32_TREE > directory-contract.log 2>&1
node "$unit/mutant.cjs" PRE_32_TREE CORRECTED_32_TREE NEW_SEMVER_MUTANT > semver-mutant.log 2>&1
node "$unit/binder-mutant.cjs" PRE_32_TREE CORRECTED_32_TREE NEW_BINDER_MUTANT > binder-mutant.log 2>&1
```

The directory contract compares all 27 output files with legacy 32 and permits
only the fifteen removed callee views and the one parameter union. It checks
both emitted comment settings, all fifteen forbidden-cast mutants, changed
arguments and helper owners, parse errors, duplicate owners, unrelated edits,
and byte/mtime stability with zero edits on an actual second adapter run.

Current ruling: the ten public method conversions are revoked and restored.
**watch.ts is 0 -> 2 and honestly leaves zero**; both omission rewrites are
declined by public key-presence counterexamples. The method-restoration section
and [current frontier](closure-frontier.md) supersede historical watch-zero proofs.

## Whole-file closure unit (October 7)

The new unit starts from integration 634ef061fc72c061e2de1606d5c8faebec4411f6.
builderState.ts, executeCommandLine.ts and moduleSpecifiers.ts are now at zero. Builder’s two iterator-inference
findings are addressed by explicit erased generic arguments, not new runtime
reads: `mapDefinedIterator<Path, string>` and `arrayFrom<Path>`.
[closure-sites.json](closure-sites.json) records each exact call, owning function,
argument shape and invariant. The adapter parses current stock 6.0.3 syntax,
requires one occurrence per owner, rejects changed arguments or type arguments,
and plans every file before writing. Insertion preserves CRLF and evaluation.

Cumulative compatibility guards also recognize adaptation 40's erased
`FileIncludeKind as Record<number, string>` cast, and adaptation 45's two
`const major = match[1]!` reads in `tryParseComponents` and `parsePartial`.
Those mandatory regex captures remain owned by adaptation 45; both reads must
be present together, asserted, and initialize the named local. They are excluded
from this partition's original occurrence inventory rather than asserted again.

The isolated 78-root census measures **builderState.ts at zero: 2 to 0**;
whole-tree diagnostics are 382 to 380. All 78 input hashes and baseline per-file
counts match run 0 of latent report 176a496. Only builderState.ts changes in that first wave.
The first auxiliary census retained main's stricter style checks; the primary
census uses the recorded feature commit's configuration on both sides.
Upstream's build regenerates its diagnostic map, so the primary census uses a
source-only snapshot and does not credit that regeneration to this unit.
See [closure proof](closure-builderState/proof.json).
Removing the first generic argument restores TS2345; replacing a ledgered `!`
with `?? 0` fails both emitted-byte and site-contract checks. An unexpected
indexed read in the last planned file fails before any source write. An extra
API declaration fails the composed API allowlist. All 26 files have
byte-identical stock JavaScript, unchanged CRLF, and zero second-run edits.
The default oracle is **106,367 passing, zero failing, zero pending**, with an
empty baseline diff. Install 5.248s, build 3.27s, tests 423.501s, total 432.082s.
Older proof totals below describe the previous unit.
The October 7 22:32 ruling sanctions adaptation 40's exact 28 API lines
(27 brands and ErrorCallback.arg0), alongside adaptation 20's 189 lines and any
mechanically proven adaptation 70 readonly lines. Adaptation 70 is not present
in this integration. [api-exceptions.cjs](api-exceptions.cjs) composes adaptation
20's parsed-owner reconstruction with [api40-sites.json](api40-sites.json),
requires the exact 27/1 owner counts, and rejects all other API edits or
reference baseline edits. Adaptation 40's pre-applied 28-line reference is also
verified. No additional baseline is accepted. The initial default oracle had
106,360 passes, an API mismatch for 20's lines and one 40-second timeout in
relationComplexityError.ts while Go builds competed for CPU. The default rerun
with only the proven API reference changes passed.

The second wave closes **executeCommandLine.ts at zero: 3 to 0**, using
`arrayFrom<[string, string | number]>` and `reduceLeftIterator<number, number>`.
The shared iterator implementations visit only yielded values; the reduction
starts at 0 and replaces its accumulator only with numeric sums. Whole-tree
census is 380 to 377. The removed arrayFrom argument mutant restores both
TS2488 destructuring errors. The first commandLineArgs[0] assertion replaced
with `?? 0` fails both the stock emitter and the specific occurrence contract.
All 26 emitted files remain byte-identical and the second run has zero edits.
[Execute proof](closure-executeCommandLine/proof.json) records the default oracle:
106,367 passing, zero failing, empty baseline diff.

watch.ts remains at two TS2375 findings, both reviewed and declined in
[closure-declined.json](closure-declined.json): the optional host methods can
legitimately be absent, and their truthful owning declarations require further
public API changes outside the exact sanctioned set. No source changed during
that review; the already-green default oracle for the identical source tree
covers it, with the reuse and fresh census documented in
[watch proof](closure-watch/proof.json).

The third wave closes **moduleSpecifiers.ts at zero: 3 to 0**. Its private
nonempty ending protocol, cache tuple absence unions and map iterator contract
are detailed in [module proof](closure-moduleSpecifiers/README.md). Whole-tree
census is 377 to 374. All changes erase to identical JavaScript, and the default
oracle passes 106,367 tests with an empty baseline diff. The twelve audited
producer/forwarder bodies and unchanged exported interface are guarded; empty
producer, missing tuple union, runtime zero-default and external-interface
mutants all fail. The second adapter run makes zero edits.

Setup: Go 0s, clang 1s, Node 1s, submodules 1s, build cache 203s, total 203s;
`nproc` is 5 (4 effective CPUs).

## Previous unit: coverage after final wave 7

All 26 assigned compiler files are reviewed. This wave reviews corePublic.ts,
performanceCore.ts and types.ts in full and adds one U-typed required-read
assertion to DiagnosticCategory[d.category], at its original evaluation point.
The reverse mapping exists for every member of DiagnosticCategory. The two
smaller files have zero element-access expressions. The 43 IndexedAccessType
nodes in types.ts are type-level lookups, have no runtime evaluation point, and
are declined as not indexed reads. The cumulative ledger has 301 entries:
96 assertions and 205 declines; fifteen source files change. No U-zero site is selected.

| File               | TS2345 before/after | TS18048 before/after | TS2532 before/after | TS2322 before/after | TS2538 before/after | Five-code before/after | Full checker before/after |
| ------------------ | ------------------: | -------------------: | ------------------: | ------------------: | ------------------: | ---------------------: | ------------------------: |
| corePublic.ts      |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                     1 / 1 |
| performanceCore.ts |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                     3 / 3 |
| types.ts           |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                   73 / 73 |

Cumulative five-code census remains **217 to 63**; incremental census remains
**63 to 63**. All 78 roots and Adamic checker options are unchanged. Every
remaining diagnostic has a reason in declined-findings.json or other-findings.json.
The [per-file path to zero](zero-readiness.md) covers all 63 target-code findings
and all 441 full-checker findings in this partition.

**New full-checker zero files: none.** The four already-zero files remain
builderPublic.ts, builderStatePublic.ts, symbolWalker.ts and performance.ts.
corePublic.ts retains its Comparison enum finding; performanceCore.ts retains
two missing Node host type bindings and one exact optional contract; types.ts
retains 73 enum syntax findings. The source adapter does not change those contracts.

Stock emitted JavaScript is byte-identical for all 26 files; the second adapter
CLI run makes zero edits and preserves CRLF. The DiagnosticCategory[d.category]!
to ?? 0 mutant is caught by the independent stock emitter and site contract,
both exiting 1, as recorded in wave7-mutant-proof.json. An unexpected indexed
read in the final planned file fails before writing any of the 26 files; proof.json
records this planning mutant. Final default oracle: **106,367 passing, zero failing,
zero pending**, with an empty baseline diff. Install 3.799s, build 7.59s,
tests 347.24s, total 358.707s.

Only adaptations 00, 10, 30 and 32 are applied; adaptation 20 is excluded.
Earlier evidence is archived under wave1/ through wave6/. Logs are
/tmp/adapt32-wave7-*.log and /tmp/adapt32-wave7-oracle/.
sourcemap.ts, transformer.ts and visitorPublic.ts belong to 33; debug.ts and
path.ts belong to 30. No files in those partitions are edited.

## Historical coverage after wave 6

This wave reviews all eight indexed expressions in expressionToTypeNode.ts
and executeCommandLine.ts. It adds four required-read assertions for a guarded
JSDoc constructor parameter and three guarded first-command-line-argument reads.
The cumulative ledger has 300 entries: 95 assertions and 205 declines across
23 reviewed files; fourteen source files change. No U-zero site is selected.
Complete inventory counts and occurrence shapes are validated before any write,
using stock TypeScript 6.0.3 ASTs, with CRLF preserved. An unexpected read added
to the last planned file fails with exit 1 and leaves all 23 files byte-identical
to their mutant inputs; proof.json records this planning mutant.

| File                    | TS2345 before/after | TS18048 before/after | TS2532 before/after | TS2322 before/after | TS2538 before/after | Five-code before/after | Full checker before/after |
| ----------------------- | ------------------: | -------------------: | ------------------: | ------------------: | ------------------: | ---------------------: | ------------------------: |
| expressionToTypeNode.ts |               1 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  1 / 0 |                     9 / 8 |
| executeCommandLine.ts   |               0 / 0 |                1 / 1 |               3 / 0 |               0 / 0 |               0 / 0 |                  4 / 1 |                    11 / 8 |

This wave five-code census is 5 to 1; cumulative census is 217 to 63, and incremental cumulative census is 67 to 63. All 78 roots and the Adamic checker options remain unchanged. Every remaining finding has its full diagnostic chain and reason in declined-findings.json or other-findings.json.

**New full-checker zero files: none.** expressionToTypeNode.ts reaches zero for the five requested codes, but still has eight other findings. executeCommandLine.ts retains one iterator-callback finding and seven other findings. The previously-zero reviewed files remain builderPublic.ts, builderStatePublic.ts, symbolWalker.ts and performance.ts.

Stock emitted JavaScript is byte-identical for all 23 files. The second adapter CLI run makes zero edits, with identical CRLF counts. The fn.parameters[0]! to ?? 0 mutant is caught by the independent stock emitter and site contract, both exiting 1; wave6-mutant-proof.json records both failures. Final default oracle: **106,367 passing, zero failing, zero pending**, with an empty baseline diff. Install 3.428s, build 7.557s, tests 330.41s, total 341.459s. Only adaptations 00, 10, 30 and 32 are applied; adaptation 20 is excluded. Logs are /tmp/adapt32-wave6-*.log and /tmp/adapt32-wave6-oracle/. Earlier proof snapshots are archived under wave1/ through wave5/.

The final ownership ruling assigns corePublic.ts, performanceCore.ts and types.ts to 32; sourcemap.ts, transformer.ts and visitorPublic.ts belong to 33 and are excluded.

## Historical coverage after wave 5

This wave reviews all 70 indexed expressions in the ten builder, watch,
resolution-cache and tsbuild files. It adds 23 required-read assertions,
with no U-zero adaptation. Complete AST inventory counts are validated, including
files with no indexed expressions; an added unledgered-expression mutant fails
with indexed inventory drift, as recorded in proof.json. The cumulative ledger has 292 entries: 91 assertions
and 201 declines across 21 reviewed files; twelve source files change.

| File                  | TS2345 before/after | TS18048 before/after | TS2532 before/after | TS2322 before/after | TS2538 before/after | Five-code before/after | Full checker before/after |
| --------------------- | ------------------: | -------------------: | ------------------: | ------------------: | ------------------: | ---------------------: | ------------------------: |
| builder.ts            |             25 / 12 |                8 / 0 |               1 / 0 |               3 / 0 |               0 / 0 |                37 / 12 |                   73 / 50 |
| builderPublic.ts      |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                     0 / 0 |
| builderState.ts       |               1 / 1 |                0 / 0 |               0 / 0 |               1 / 1 |               0 / 0 |                  2 / 2 |                     6 / 6 |
| builderStatePublic.ts |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                     0 / 0 |
| watch.ts              |               2 / 0 |                0 / 0 |               1 / 0 |               2 / 2 |               0 / 0 |                  5 / 2 |                   15 / 12 |
| watchPublic.ts        |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                   19 / 19 |
| watchUtilities.ts     |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                     6 / 6 |
| resolutionCache.ts    |               6 / 3 |                2 / 2 |               4 / 0 |               2 / 2 |               0 / 0 |                 14 / 7 |                   28 / 21 |
| tsbuild.ts            |               0 / 0 |                0 / 0 |               0 / 0 |               0 / 0 |               0 / 0 |                  0 / 0 |                     1 / 1 |
| tsbuildPublic.ts      |              17 / 1 |                3 / 3 |               0 / 0 |               2 / 0 |               0 / 0 |                 22 / 4 |                   40 / 21 |

The new files five-code census is 80 to 27. Cumulative census is 212 to 62; incremental cumulative census is 115 to 62. All 78 roots and the Adamic checker options remain unchanged. Every remaining finding is listed with a reviewed reason in declined-findings.json or other-findings.json.

**New full-checker zero files: none.** Reviewed files already at zero are builderPublic.ts, builderStatePublic.ts, symbolWalker.ts, performance.ts. The remaining contracts include iterator callback overloads, exact optional properties, return paths, enum/namespace syntax, and incompatible watcher callbacks. No additional initializer or fallback is introduced.

Stock emitted JavaScript remains byte-identical for all 21 files. The second adapter CLI run makes zero edits, with CRLF unchanged. The affectedFiles[affectedFilesIndex]! to ?? 0 mutant is caught by the stock emitter and site contract, both exiting 1; wave5-mutant-proof.json records the failures. Final default oracle: **106,367 passing, zero failing, zero pending**, with an empty baseline diff. Install 4.456s, build 15.181s, tests 413.644s, total 433.359s. The tree contains only adaptations 00, 10, 30 and 32; adaptation 20 is absent.

Two preliminary oracle attempts were stopped during review when the census exposed the required library-name and root-component reads. No green result is claimed for those attempts. Final logs are /tmp/adapt32-wave5-*-reviewed.log and /tmp/adapt32-wave5-oracle-reviewed/. Prior evidence is archived under wave1/ through wave4/.

## Historical coverage after wave 4

This wave reviews all 58 indexed expressions in moduleNameResolver.ts (17),
moduleSpecifiers.ts (12), and sys.ts (29). It adds one required path-mapping
array read and two bounded dense Buffer byte reads. The cumulative ledger has
222 entries: 68 assertions and 154 declines across eleven reviewed files;
eight files change. No U-zero site is selected. All files are planned before
any write, using stock 6.0.3 AST occurrence addresses and unchanged CRLF.

| File                  | TS2345 before/after | TS18048 before/after | TS2532 before/after | TS2322 before/after | TS2538 before/after | Five-code before/after | Full checker incremental before/after |
| --------------------- | ------------------: | -------------------: | ------------------: | ------------------: | ------------------: | ---------------------: | ------------------------------------: |
| moduleNameResolver.ts |               3 / 3 |                0 / 0 |               0 / 0 |               4 / 4 |               0 / 0 |                  7 / 7 |                               38 / 38 |
| moduleSpecifiers.ts   |               1 / 1 |                0 / 0 |               1 / 0 |               1 / 1 |               0 / 0 |                  3 / 2 |                               12 / 11 |
| sys.ts                |               1 / 1 |                0 / 0 |               0 / 0 |               1 / 1 |               0 / 0 |                  2 / 2 |                               61 / 61 |

The new files' five-code census is 12 to 11; cumulative census is 132 to 35
and incremental census is 36 to 35. Before and after retain all 78 compiler
roots and unchanged Adamic checker options. Every remaining target-code and
other-code diagnostic is recorded with its full chain and reviewed reason in
`declined-findings.json` and `other-findings.json`. `whole-files.json` gives
original 00+10+30 and cumulative full-checker totals. Its sys.ts original total
of 62 includes a finding already removed by a previous wave; this wave's
incremental sys.ts total remains 61.

**New full-checker zero files: none.** The already-zero reviewed files remain
symbolWalker.ts and performance.ts. The new files retain exact optional
contracts, return-path and enum findings; sys.ts also retains missing Node
host types and unknown catches. typesVersions values are deliberately checked
and diagnosed by the caller, and an invalid preferred ending already fails in
Debug.assertNever. Neither is replaced by an assertion.

Stock emitted JavaScript is byte-identical for all eleven files. The second
actual adapter CLI run makes zero edits. A `paths[key]!` to `?? 0` mutant is
caught by the independent stock JavaScript comparison and the site contract,
each exiting 1; `wave4-mutant-proof.json` records both. Final default oracle: **106,367 passing, zero failing, zero pending**,
with an empty baseline diff. Install 3.686s, build 7.822s, tests 334.644s,
total 346.217s. The tree contains only 00, 10, 30 and 32, excluding adaptation 20.
Prior evidence is archived under wave1/, wave2/ and wave3/.

Actual logs are `/tmp/adapt32-wave4-*.log`; the default oracle's full phase
logs are in `/tmp/adapt32-wave4-oracle/`. Run the cumulative reproduction
commands below; the new mutant command is:

```sh
node "$unit/wave-mutant.cjs" /tmp/adapt32-before /tmp/adapt32-after /tmp/new-wave4-mutant moduleSpecifiers.ts 'paths[key]' > /tmp/new-wave4-mutant.log 2>&1
```

## Historical coverage after wave 3

Wave 3 reviews **all 60 indexed expressions in program.ts and all 67 in
commandLineParser.ts** and adds 35 and 11 required-read assertions respectively.
The cumulative adapter reviews eight files, changes six, and has 164 ledger
entries: **65 assertions and 99 declines**, with no U-zero adaptations.
The existing `options[setting] ?? defaultValue` is recorded as an unchanged
handling shape; the adapter validates its right operand and does not introduce
a default there. All eight files are planned before any is written.

| Wave 3 file          | TS2345 before/after | TS18048 before/after | TS2532 before/after | TS2322 before/after | TS2538 before/after | Five-code total before/after | Full checker before/after |
| -------------------- | ------------------: | -------------------: | ------------------: | ------------------: | ------------------: | ---------------------------: | ------------------------: |
| program.ts           |              32 / 6 |               13 / 0 |               3 / 0 |               3 / 0 |               1 / 0 |                       52 / 6 |                   90 / 38 |
| commandLineParser.ts |              10 / 4 |                5 / 0 |               3 / 0 |               4 / 4 |               1 / 0 |                       23 / 8 |                   40 / 25 |

Cumulative five-code census: **120 to 24**. Wave 3 incremental census across
the eight reviewed files: **85 to 24**. All remaining findings have their full
diagnostic chain and reason in `declined-findings.json` (24 target-code
findings) or `other-findings.json` (78 findings outside those codes).
The before and after census use all 78 roots and unchanged Adamic options.

**New whole files at zero in this wave: none.** Among reviewed partition
files, `symbolWalker.ts` and `performance.ts` remain at zero for the full
checker, both already zero before these waves. Program and command-line parser
retain optional-property, enum, return-path, catch/iterator and validation
findings. Assertions cannot legitimately repair those contracts under the
required-indexed-read scope. `whole-files.json` records every full-checker code
count and zero-file result for the eight reviewed files. This does not claim
the 40-of-78 target is met.

Stock 6.0.3 emitted JavaScript is byte-identical for all eight files. CRLF
counts are unchanged and the second actual CLI invocation makes zero edits.
`wave-mutant.cjs` substitutes `(commonPathComponents[i] ?? 0)` in program.ts
and `(args[i] ?? 0)` in commandLineParser.ts in separate scratch trees. Both
independent stock emit comparisons fail with exit 1, and both site checks fail
with exit 1. `wave3-program-mutant-proof.json` and
`wave3-command-mutant-proof.json` record the results. The mutants are absent
from the final tree.

Wave 3 default oracle: **106,367 passing, zero failing, zero pending**;
install, build and tests each exited 0, with an empty (0-byte) baseline diff.
Install took 4.981s, build 19.321s, tests 449.445s, total 473.805s.
The first attempted run was stopped after the census exposed a second
cache-setter argument error hidden behind its first argument error. Orphaned
workers from that attempt were terminated; its result is not proof. The final
run builds and tests the corrected paired resolution read ledgered above.
The final tree contains 00, 10, 30 and this adapter, without adaptation 20.
Prior-wave results are preserved under `wave1/` and `wave2/` and in commits
`85be312` and `fa8928a`. Historical tables below describe those earlier waves;
current root-level census, proof and finding files describe wave 3.

To reproduce wave 3, prepare the pinned 00+10+30 before tree and an after
copy, then run the adapter, census, verify and oracle commands in the
Reproduction section. Additional mutant commands are:

```sh
node "$unit/wave-mutant.cjs" /tmp/adapt32-before /tmp/adapt32-after /tmp/new-program-mutant program.ts 'commonPathComponents[i]' > /tmp/new-program-mutant.log 2>&1
node "$unit/wave-mutant.cjs" /tmp/adapt32-before /tmp/adapt32-after /tmp/new-command-mutant commandLineParser.ts 'args[i]' > /tmp/new-command-mutant.log 2>&1
```

Actual final-wave logs are `/tmp/adapt32-wave3-*-final.log`, with full oracle
phase logs under `/tmp/adapt32-wave3-oracle-final/`. Final raw census is under
`/tmp/adapt32-wave3-census-final/`. The scope remains this adaptation directory;
`debug.ts` and `path.ts` are excluded and no source checkout is committed.

## Historical waves 1 and 2

Waves 1 and 2 were a **partial partition 32**, on TypeScript 6.0.3 at
`050880ce59e30b356b686bd3144efe24f875ebc8`. It adds **19 required-read `!`
checks** in `binder.ts`, `semver.ts`, `programDiagnostics.ts`, and `tracing.ts`. It also
reviews `symbolWalker.ts` and `performance.ts` without changing them. The
ledger has one entry for each of the 37 parsed indexed expressions in these
six files: 19 asserted and eighteen declined. No U-zero site was selected.

**debug.ts and path.ts belong to adaptation 30 and are excluded**, following
the user's updated ownership ruling. No checker, emitter, factory, parser,
scanner, core, utilities, transformer, or other partition file is edited by
this adapter. All new repository files are under this directory. TypeScript
source remains in scratch checkouts and is never committed.

## Method

The adapter follows adaptation 30: stock TypeScript 6.0.3 parses current text,
addresses expressions by occurrence rather than line offsets, validates total
occurrence counts, and plans every selected file before writing any. Each
required read gets `!` at its original evaluation point. CRLF bytes, repeated
reads, callback boundaries, and existing optional handling are preserved. There
are no new optional chains, skips, hoists, defaults, or uninitialized assertions.
Classes and one-line invariants are recorded in `sites.json` and below.

`!` is the user's loud required-value check natively and erased syntax on Node.
The ledger states obligations of populated compiler structures, not a proof
that arbitrary arrays are dense. Invalid states can fail loudly in Adamic.
Stock emitted JavaScript is byte-identical for every selected file.

## Prerequisites and toolchain

Base main: `e011f8f60899586d6373a5ccb07335ad82cfbf3c`.
Adaptation 10: `a3ef0dc93d5b2a6cf58f74669c763dc83a1aad0e`.
Adaptation 30: `07f637cccd600dbafb09cae3d5a57541fffe9f5e`.
Both prerequisite branches were merged before this unit was written.
Adaptation 20 is excluded. The scratch before tree contains 00, 10, and 30;
the after tree adds this adapter only.

`bash cloud/setup.sh` passed: Go ready 1s, clang ready 1s, Node ready 1s,
submodules ready 1s, build cache warm 298s, total 298s. `nproc` is 5 and
`cpu.max` is `400000 100000`. Commands source
`/workspace/adamic-tools/env.sh`. Node 24.19.0, Go 1.27.1, clang 20.1.8.

## Census for waves 1 and 2

The unchanged Adamic loader options check all 78 prepared compiler roots.
The exporter uses the same Go overlay as adaptation 30 and never invokes the
meter's implicit optional-declaration adaptation. These tables retain exactly
the reviewed six files and requested codes; full diagnostic chains are saved
in `census-before.json` and `census-after.json`.

| File                         | TS2345 | TS18048 | TS2532 | TS2322 | TS2538 |  Total |
| ---------------------------- | -----: | ------: | -----: | -----: | -----: | -----: |
| semver.ts before             |     12 |       3 |      0 |      0 |      0 |     15 |
| semver.ts after              |      9 |       1 |      0 |      0 |      0 |     10 |
| programDiagnostics.ts before |      4 |       0 |      0 |      2 |      0 |      6 |
| programDiagnostics.ts after  |      0 |       0 |      0 |      0 |      0 |      0 |
| tracing.ts before            |      2 |      15 |      2 |      1 |      0 |     20 |
| tracing.ts after             |      0 |       0 |      0 |      0 |      0 |      0 |
| symbolWalker.ts before       |      0 |       0 |      0 |      0 |      0 |      0 |
| symbolWalker.ts after        |      0 |       0 |      0 |      0 |      0 |      0 |
| performance.ts before        |      0 |       0 |      0 |      0 |      0 |      0 |
| performance.ts after         |      0 |       0 |      0 |      0 |      0 |      0 |
| binder.ts before             |      1 |       1 |      1 |      1 |      0 |      4 |
| binder.ts after              |      0 |       0 |      0 |      0 |      0 |      0 |
| **Total before**             |     19 |      19 |      3 |      4 |      0 | **45** |
| **Total after**              |      9 |       1 |      0 |      0 |      0 | **10** |

Every remaining requested-code finding is listed here and in
`declined-findings.json`:

| Site             | Code    | Reason                                                                                                                                      |
| ---------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| semver.ts:149:25 | TS2345  | major is a destructured regexp capture, not an element-access expression; its mandatory capture invariant needs a separate adaptation.      |
| semver.ts:287:48 | TS18048 | simple is a split/for-of binding, not an indexed read, under the checker regex/string model.                                                |
| semver.ts:288:48 | TS2345  | rangeRegExp capture 1 is optional and parseComparator handles undefined; its string parameter declaration does not represent that contract. |
| semver.ts:302:20 | TS2345  | major is derived from a destructured regexp capture, not an indexed expression at this use.                                                 |
| semver.ts:302:42 | TS2345  | major is derived from a destructured regexp capture, not an indexed expression at this use.                                                 |
| semver.ts:303:20 | TS2345  | major is derived from a destructured regexp capture, not an indexed expression at this use.                                                 |
| semver.ts:304:20 | TS2345  | major is derived from a destructured regexp capture, not an indexed expression at this use.                                                 |
| semver.ts:319:21 | TS2345  | leftResult.major inherits the destructured-capture type; this is a property read, not an indexed read.                                      |
| semver.ts:323:21 | TS2345  | rightResult.major inherits the destructured-capture type; this is a property read, not an indexed read.                                     |
| semver.ts:339:21 | TS2345  | rightResult.major inherits the destructured-capture type; this is a property read, not an indexed read.                                     |

Five-code findings fall from **45 to 10**. This does not mean all six files
pass the complete checker. `symbolWalker.ts` and `performance.ts` have no
checker findings both before and after. `programDiagnostics.ts` still has
TS2412, and `tracing.ts` still has ten findings across TS1294, TS18046, TS2379,
TS2412, and TS2591. These are outside this required-indexed-read wave.
`other-findings.json` lists every remaining diagnostic outside the five codes
in the six reviewed files, with its reason for exclusion.

## Proof for waves 1 and 2

`verify.cjs` independently emits each file with stock 6.0.3 and requires
byte-identical JavaScript. It also checks newline and CRLF counts, every site
contract, and idempotence. All six files pass. A second actual adapter CLI
run reports zero assertions and zero U-zero edits for each file.

The mutant changes `left[i]!` in semver's prerelease comparison to
`(left[i] ?? 0)`. The independent emitted-JavaScript comparison fails with
`unexpected emitted JavaScript change in semver.ts`, exit 1. The adapter's
site check independently fails with `required read defaulted: semver.ts:171:32`,
exit 1. `mutant.cjs` reproduces both failures in a new scratch tree and
`mutant-proof.json` records them. The mutant is absent from the final tree.
No oracle or census mutant result is claimed.

The support wave default oracle passed: 106367 passing, 0 failing, 0 pending,
empty baseline diff. Its full evidence is under `wave1/`. The binder wave
also passed the default oracle: **106367 passing, 0 failing, 0 pending**,
all phase exits 0, and an empty (0-byte) `baseline.diff`. Install took 4.725s,
build 10.853s, tests 521.665s, total 537.303s. The tree contains 00, 10, 30,
and both waves of 32; adaptation 20 is absent. `oracle-report.json` records
the exact commands and result.
An earlier scratch oracle containing path.ts checks was stopped after the
ownership correction; it exited 1 and is not used as passing evidence.

## Binder wave

Wave 2 adds four binder assertions after the support wave was pushed. Its
incremental census is 14 to 10 across the six reviewed files; binder alone is
4 to 0. Cumulative baseline counts are 45 to 10. All ten remaining requested-code
findings are the semver findings listed above. Binder also retains eighteen
findings outside these codes: TS1294, TS2412, TS7029, and TS7030.

`binder-mutant.cjs` replaces `antecedents[0]!` with `(antecedents[0] ?? 0)`.
Both the stock emitted-JavaScript comparison and the site check fail with exit 1.
The original semver mutant is retained. Each wave has its own default oracle
run; the support wave evidence is preserved under `wave1/`.

## Reproduction

Prepare a pinned scratch tree with adaptations 00, 10, and 30 only, then copy
it to a separate after tree. From the repository:

```sh
source /workspace/adamic-tools/env.sh
export NODE_PATH=/home/agent/.cache/adamic-stage3/api/node_modules
unit=stage3/adapt/32-indexed-reads-program
bash "$unit/census.sh" /tmp/adapt32-before /tmp/new-cumulative-before > /tmp/new-cumulative-before.log 2>&1
node "$unit/adapt.cjs" /tmp/adapt32-after > /tmp/new-cumulative-adapt.log 2>&1
bash "$unit/census.sh" /tmp/adapt32-after /tmp/new-cumulative-after > /tmp/new-cumulative-after.log 2>&1
node "$unit/verify.cjs" /tmp/adapt32-before /tmp/adapt32-after > /tmp/new-cumulative-verify.log 2>&1
node "$unit/adapt.cjs" /tmp/adapt32-after > /tmp/new-cumulative-idempotence.log 2>&1
node "$unit/mutant.cjs" /tmp/adapt32-before /tmp/adapt32-after /tmp/new-cumulative-mutant > /tmp/new-cumulative-mutant.log 2>&1
node "$unit/binder-mutant.cjs" /tmp/adapt32-before /tmp/adapt32-after /tmp/new-binder-mutant > /tmp/new-binder-mutant.log 2>&1
stage3/oracle/run.sh /tmp/adapt32-after /tmp/new-cumulative-oracle > /tmp/new-cumulative-oracle.log 2>&1
```

`CENSUS_TYPESCRIPT` may select the absolute stock typescript.js path instead
of `NODE_PATH`. Actual logs use `/tmp/adapt32-wave1-*` and `/tmp/adapt32-wave2-*`; complete
oracle phase logs are under `/tmp/adapt32-wave1-oracle/` and
`/tmp/adapt32-wave2-oracle/`. Support commit: `85be312`.

## Remaining partition work

All 26 assigned compiler files are reviewed. The remaining 63 five-code findings and every full-checker blocker are accounted for in [zero-readiness.md](zero-readiness.md). Other partitions, including adaptation 30 and emit partition 33, remain excluded.
This unit does not establish the critical-path target of 40 complete compiler
files past the checker. The whole Adamic
repository gate, native tsc build, browser integration, and ESLint-rule tests
are not run for this source-adaptation-only wave.

## Site ledger

| Site                          | Read                                        | Class      | Action  | Invariant or decline reason                                                                           |
| ----------------------------- | ------------------------------------------- | ---------- | ------- | ----------------------------------------------------------------------------------------------------- |
| types.ts:7321:18              | `DiagnosticCategory[d.category]`            | U-typed    | assert  | Every DiagnosticCategory member has an enum reverse name.                                             |
| programDiagnostics.ts:192:30  | `file.libReferenceDirectives[reason.index]` | U-position | assert  | The lib-reference reason index comes from this source file directive list.                            |
| programDiagnostics.ts:253:94  | `fileIncludeReasons[0]`                     | U-endpoint | assert  | Processing an extra reason pushes its diagnostic before this cache merge reads the first element.     |
| programDiagnostics.ts:256:123 | `fileIncludeReasons[0]`                     | U-endpoint | assert  | Processing an extra reason pushes its diagnostic before this cache merge reads the first element.     |
| programDiagnostics.ts:365:60  | `rootNames[reason.index]`                   | U-position | assert  | The root-file inclusion reason records an index into this program root-name list.                     |
| programDiagnostics.ts:382:66  | `resolvedProjectReferences?.[reason.index]` | U-position | decline | Debug.checkDefined already checks the optional indexed result.                                        |
| programDiagnostics.ts:397:25  | `referencesSyntax.elements[index]`          | U-position | assert  | The syntax array length guard covers the project-reference index recorded during reference traversal. |
| programDiagnostics.ts:410:122 | `options.lib[reason.index]`                 | U-position | assert  | A LibFile reason with an index refers to the populated explicit compiler-options lib list.            |
| semver.ts:171:32              | `left[i]`                                   | U-parallel | assert  | The loop uses the minimum length of populated prerelease identifier arrays.                           |
| semver.ts:172:33              | `right[i]`                                  | U-parallel | assert  | The loop uses the minimum length of populated prerelease identifier arrays.                           |
| semver.ts:283:30              | `match[1]`                                  | U-regex    | assert  | A successful hyphenRegExp match requires the nonempty left partial-version capture.                   |
| semver.ts:283:40              | `match[2]`                                  | U-regex    | assert  | A successful hyphenRegExp match requires the nonempty right partial-version capture.                  |
| semver.ts:288:48              | `match[1]`                                  | U-regex    | decline | rangeRegExp capture 1 is optional; parseComparator handles undefined in its switch.                   |
| semver.ts:288:58              | `match[2]`                                  | U-regex    | assert  | A successful rangeRegExp match requires the nonempty partial-version capture 2.                       |
| symbolWalker.ts:76:17         | `visitedTypes[type.id]`                     | U-table    | decline | The visited-type table is deliberately sparse; absence means not yet visited.                         |
| symbolWalker.ts:79:13         | `visitedTypes[type.id]`                     | U-table    | decline | This is a pure store marking the type visited, not an indexed read.                                   |
| symbolWalker.ts:190:17        | `visitedSymbols[symbolId]`                  | U-table    | decline | The visited-symbol table is deliberately sparse; absence means not yet visited.                       |
| symbolWalker.ts:193:13        | `visitedSymbols[symbolId]`                  | U-table    | decline | This is a pure store marking the symbol visited, not an indexed read.                                 |
| tracing.ts:122:13             | `legend[legend.length - 1]`                 | U-endpoint | assert  | startTracing pushes the current trace record before stopTracing updates it.                           |
| tracing.ts:175:66             | `eventStack[index]`                         | U-position | assert  | pop and popAll pass an in-range index into stack entries populated by push.                           |
| tracing.ts:220:27             | `legend[legend.length - 1]`                 | U-endpoint | assert  | startTracing pushes the current trace record before dumpTypes reads its path.                         |
| tracing.ts:230:26             | `types[i]`                                  | U-loop     | assert  | dumpTypes traverses the populated catalog built by recordType at its bounded index.                   |
| tracing.ts:332:47             | `symbol?.declarations?.[0]`                 | U-endpoint | decline | getLocation accepts undefined for a missing symbol or first declaration.                              |

| binder.ts:1428:20 | `antecedents[0]` | U-endpoint | assert | addAntecedent builds a populated flow list and length === 1 selects its sole flow node. |
| binder.ts:1746:21 | `clauses[i]` | U-loop | assert | The outer loop and guarded increment keep i inside the parser-built populated switch-clause list. |
| binder.ts:1750:22 | `clauses[i]` | U-loop | decline | bind explicitly accepts undefined and handles absence nearby; preserve this optional argument read. |
| binder.ts:1757:28 | `clauses[i]` | U-loop | assert | The outer loop and guarded increment keep i inside the parser-built populated switch-clause list. |
| binder.ts:1933:17 | `state.inStrictModeStack[state.stackIndex]` | U-position | decline | This is a pure store saving the mode, not an indexed read. |
| binder.ts:1934:17 | `state.parentStack[state.stackIndex]` | U-position | decline | This is a pure store saving the parent, not an indexed read. |
| binder.ts:2005:39 | `state.inStrictModeStack[state.stackIndex]` | U-position | decline | Stack slot zero is deliberately undefined; the following test handles missing saved modes. |
| binder.ts:2006:33 | `state.parentStack[state.stackIndex]` | U-position | decline | Stack slot zero is deliberately undefined; the following test handles missing saved parents. |
| binder.ts:3205:54 | `node.arguments[0]` | U-endpoint | decline | BindableObjectDefinePropertyCall already types arguments as a populated three-element tuple. |
| binder.ts:3372:64 | `node.arguments[0]` | U-endpoint | decline | The existing PropertyAccessExpression cast covers this tuple read; no required indexed-absence finding remains. |
| binder.ts:3399:61 | `node.arguments[0]` | U-endpoint | decline | BindableObjectDefinePropertyCall already types arguments as a populated three-element tuple. |
| binder.ts:3401:77 | `node.arguments[0]` | U-endpoint | decline | BindableObjectDefinePropertyCall already types arguments as a populated three-element tuple. |
| binder.ts:3490:22 | `declaration.arguments[2]` | U-endpoint | decline | The isBindableObjectDefinePropertyCall guard supplies a three-element tuple with a required descriptor at index 2. |
| binder.ts:3501:22 | `declaration.arguments[2]` | U-endpoint | decline | The isBindableObjectDefinePropertyCall guard supplies a three-element tuple with a required descriptor at index 2. |
| binder.ts:3636:63 | `symbolExport.declarations[0]` | U-endpoint | assert | A conflicting bound prototype export symbol has a populated declaration list whose first declaration receives the diagnostic. |

## Wave 3 site ledger

| Site                          | Read                                                                         | Class                        | Action                            | Invariant or decline reason                                                                                                                      |
| ----------------------------- | ---------------------------------------------------------------------------- | ---------------------------- | --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| program.ts:357:38             | `commonPathComponents[i]`                                                    | U-parallel                   | assert                            | The minimum-length loop traverses both populated normalized path-component arrays.                                                               |
| program.ts:357:88             | `sourcePathComponents[i]`                                                    | U-parallel                   | assert                            | The minimum-length loop traverses both populated normalized path-component arrays.                                                               |
| program.ts:996:18             | `node.elements[0]`                                                           | U-endpoint                   | assert                            | The import-attribute length-one guard selects the sole parser-populated attribute.                                                               |
| program.ts:1152:16            | `components[1]`                                                              | U-endpoint                   | decline                           | The component is used only in string concatenation, which already accepts absence; no required-value indexed finding exists.                     |
| program.ts:1154:12            | `components[i]`                                                              | U-loop                       | decline                           | The while condition tests component presence before comparison and concatenation; absence terminates traversal.                                  |
| program.ts:1154:29            | `components[i]`                                                              | U-loop                       | decline                           | The while condition tests component presence before comparison and concatenation; absence terminates traversal.                                  |
| program.ts:1155:41            | `components[i]`                                                              | U-loop                       | decline                           | The while condition tests component presence before comparison and concatenation; absence terminates traversal.                                  |
| program.ts:1208:29            | `file.referencedFiles[index]`                                                | U-position                   | assert                            | The ReferencedFile reason records an index into the corresponding populated source-file reference list.                                          |
| program.ts:1211:29            | `file.typeReferenceDirectives[index]`                                        | U-position                   | assert                            | The ReferencedFile reason records an index into the corresponding populated source-file reference list.                                          |
| program.ts:1212:93            | `file.typeReferenceDirectives[index]`                                        | U-position                   | assert                            | The ReferencedFile reason records an index into the corresponding populated source-file reference list.                                          |
| program.ts:1215:29            | `file.libReferenceDirectives[index]`                                         | U-position                   | assert                            | The ReferencedFile reason records an index into the corresponding populated source-file reference list.                                          |
| program.ts:1282:46            | `program.getResolvedProjectReferences()[index]`                              | U-parallel                   | decline                           | resolvedProjectReferenceUptoDate accepts undefined for unresolved references and handles it nearby.                                              |
| program.ts:1311:25            | `oldResolvedRef.commandLine.projectReferences[index]`                        | U-parallel                   | assert                            | Resolved child references and commandLine.projectReferences share their recorded index; the original reference list is populated.                |
| program.ts:1525:24            | `options[option.name]`                                                       | U-table                      | decline                           | typeof deliberately inspects an optional compiler option value.                                                                                  |
| program.ts:1796:55            | `automaticTypeDirectiveNames[i]`                                             | U-loop                       | assert                            | The bounded loop indexes the populated automatic type-directive name list.                                                                       |
| program.ts:1796:107           | `resolutions[i]`                                                             | U-parallel                   | assert                            | The resolution worker returns one record per automatic type-directive name, including failed resolutions; the cache setter requires that record. |
| program.ts:1798:21            | `automaticTypeDirectiveNames[i]`                                             | U-loop                       | assert                            | The bounded loop indexes the populated automatic type-directive name list.                                                                       |
| program.ts:1800:21            | `resolutions[i]`                                                             | U-parallel                   | assert                            | The resolution worker returns one resolution record per automatic type-directive name, including unsuccessful resolutions.                       |
| program.ts:1803:40            | `automaticTypeDirectiveNames[i]`                                             | U-loop                       | assert                            | The bounded loop indexes the populated automatic type-directive name list.                                                                       |
| program.ts:1804:36            | `resolutions[i]`                                                             | U-parallel                   | decline                           | The existing optional chain explicitly handles a missing resolution record or resolved directive.                                                |
| program.ts:1861:38            | `parent?.commandLine.projectReferences[index]`                               | U-parallel                   | decline                           | The optional parent reference is tested by the existing root-reference fallback.                                                                 |
| program.ts:1861:87            | `oldProgram.getProjectReferences()[index]`                                   | U-parallel                   | assert                            | When the optional parent reference is absent, the callback index addresses the populated old root-reference list.                                |
| program.ts:2261:27            | `entries[i]`                                                                 | U-loop                       | assert                            | The bounded loop traverses the populated resolution-entry input list.                                                                            |
| program.ts:2284:21            | `(result ??= new Array(entries.length))[i]`                                  | U-position                   | decline                           | The indexed target is a pure store assembling the resolution list, not an indexed read.                                                          |
| program.ts:2302:21            | `(result ??= new Array(entries.length))[i]`                                  | U-position                   | decline                           | The indexed target is a pure store assembling the resolution list, not an indexed read.                                                          |
| program.ts:2315:52            | `result[unknownEntryIndices[index]]`                                         | U-position                   | decline                           | The indexed target is a pure store assembling the resolution list, not an indexed read.                                                          |
| program.ts:2315:59            | `unknownEntryIndices[index]`                                                 | U-parallel                   | assert                            | Unknown entries and their original indices are pushed together and the resolution worker returns one record per unknown entry.                   |
| program.ts:2324:32            | `(parent ? parent.commandLine.projectReferences : projectReferences)[index]` | U-parallel                   | assert                            | forEachProjectReference supplies the index shared by the populated original project-reference list and its resolution list.                      |
| program.ts:2981:46            | `lineStarts[line]`                                                           | U-position                   | decline                           | String.slice accepts an absent offset; its existing end-of-file handling remains unchanged.                                                      |
| program.ts:2981:64            | `lineStarts[line + 1]`                                                       | U-position                   | decline                           | String.slice accepts an absent offset; its existing end-of-file handling remains unchanged.                                                      |
| program.ts:3116:70            | `parent.modifiers[decoratorIndex]`                                           | U-position                   | assert                            | A successful guarded findIndex supplies the index of an existing parser-populated modifier.                                                      |
| program.ts:3124:78            | `parent.modifiers[decoratorIndex]`                                           | U-position                   | assert                            | A successful guarded findIndex supplies the index of an existing parser-populated modifier.                                                      |
| program.ts:3130:69            | `parent.modifiers[trailingDecoratorIndex]`                                   | U-position                   | assert                            | A successful guarded findIndex supplies the index of an existing parser-populated modifier.                                                      |
| program.ts:3131:69            | `parent.modifiers[decoratorIndex]`                                           | U-position                   | assert                            | A successful guarded findIndex supplies the index of an existing parser-populated modifier.                                                      |
| program.ts:3479:58            | `supportedExtensions[0]`                                                     | U-endpoint                   | decline                           | forEach accepts an absent extension group and handles it without dereferencing the result.                                                       |
| program.ts:3526:30            | `(FileIncludeKind as any)[reason.kind]`                                      | U-table                      | decline                           | The existing any cast is a tracing enum-name lookup, not a required indexed-absence finding.                                                     |
| program.ts:3780:25            | `file.typeReferenceDirectives[index]`                                        | U-loop                       | assert                            | The bounded type-directive loop traverses the populated source-file directive list.                                                              |
| program.ts:3781:52            | `resolutions[index]`                                                         | U-parallel                   | assert                            | The type-resolution worker returns one resolution record per type directive, even for failed resolutions.                                        |
| program.ts:3923:36            | `resolutions[index]`                                                         | U-parallel                   | assert                            | The resolution worker returns one record per module name and the adjacent assertion checks equal list lengths.                                   |
| program.ts:3924:36            | `moduleNames[index]`                                                         | U-loop                       | assert                            | The bounded module-resolution loop traverses the populated module-name list.                                                                     |
| program.ts:3925:66            | `moduleNames[index]`                                                         | U-loop                       | assert                            | The bounded module-resolution loop traverses the populated module-name list.                                                                     |
| program.ts:3926:57            | `resolutions[index]`                                                         | U-parallel                   | assert                            | The resolution worker returns one record per module name and the adjacent assertion checks equal list lengths.                                   |
| program.ts:3927:81            | `resolutions[index]`                                                         | U-parallel                   | assert                            | The resolution worker returns one record per module name and the adjacent assertion checks equal list lengths.                                   |
| program.ts:3957:36            | `file.imports[index]`                                                        | U-parallel                   | decline                           | isInJSFile explicitly accepts undefined; the adjacent required flags read carries the populated-import obligation.                               |
| program.ts:3957:62            | `file.imports[index]`                                                        | U-parallel                   | assert                            | The earlier index < file.imports.length condition guards this read in the populated imports portion of moduleNames.                              |
| program.ts:4148:29            | `options.paths[key]`                                                         | U-table                      | decline                           | isArray validates the optional or malformed path-option value and diagnoses invalid values in the else branch.                                   |
| program.ts:4149:33            | `options.paths[key]`                                                         | U-table                      | assert                            | The preceding isArray check establishes that the paths entry exists and is an array.                                                             |
| program.ts:4154:39            | `options.paths[key][i]`                                                      | U-loop                       | decline                           | The substitution value is deliberately validated with typeof and diagnosed when absent or malformed.                                             |
| program.ts:4154:39            | `options.paths[key]`                                                         | U-table                      | assert                            | The preceding isArray check establishes that the paths entry exists and is an array.                                                             |
| program.ts:4374:13            | `ModuleKind[moduleKind]`                                                     | U-table                      | decline                           | The existing enum lookup condition or fallback handles absence; the optional diagnostic-name value is accepted.                                  |
| program.ts:4378:36            | `ModuleKind[moduleKind]`                                                     | U-table                      | decline                           | The existing enum lookup condition or fallback handles absence; the optional diagnostic-name value is accepted.                                  |
| program.ts:4379:42            | `ModuleResolutionKind[moduleKindName as any]`                                | U-table                      | decline                           | The existing enum lookup condition or fallback handles absence; the optional diagnostic-name value is accepted.                                  |
| program.ts:4383:13            | `ModuleResolutionKind[moduleResolution]`                                     | U-table                      | decline                           | The existing enum lookup condition or fallback handles absence; the optional diagnostic-name value is accepted.                                  |
| program.ts:4387:42            | `ModuleResolutionKind[moduleResolution]`                                     | U-table                      | decline                           | The existing enum lookup condition or fallback handles absence; the optional diagnostic-name value is accepted.                                  |
| program.ts:4557:54            | `ModuleKind[options.module]`                                                 | U-table                      | decline                           | createDeprecatedDiagnostic explicitly accepts an absent diagnostic value.                                                                        |
| program.ts:4593:29            | `(parent ? parent.commandLine.projectReferences : projectReferences)[index]` | U-parallel                   | assert                            | forEachProjectReference supplies the index shared by the populated original project-reference list and its resolution list.                      |
| program.ts:4624:121           | `initializer.elements[valueIndex]`                                           | U-position                   | assert                            | The syntax-array length guard covers the recorded nonnegative option/reference index in a populated parser array.                                |
| program.ts:4673:123           | `referencesSyntax.elements[index]`                                           | U-position                   | assert                            | The syntax-array length guard covers the recorded nonnegative option/reference index in a populated parser array.                                |
| program.ts:5099:53            | `option[d.skippedOn]`                                                        | U-table                      | decline                           | The optional compiler flag is deliberately tested for truthiness.                                                                                |
| program.ts:5191:40            | `imports[index]`                                                             | U-position                   | assert                            | The resolution-index contract and imports.length guard select a populated import string literal.                                                 |
| commandLineParser.ts:274:55   | `entry[0]`                                                                   | U-endpoint                   | decline                           | libEntries is already typed as fixed two-element tuples, so entry[0] is a required string in the checker.                                        |
| commandLineParser.ts:1979:23  | `args[i]`                                                                    | U-loop                       | assert                            | The while-loop bound covers the populated command-line or response-file argument list before i is incremented.                                   |
| commandLineParser.ts:2048:26  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2050:13  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2055:17  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2070:14  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2074:13  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2077:21  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2077:79  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2082:38  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2083:21  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2090:21  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2090:70  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2094:61  | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2095:21  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2105:21  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2105:101 | `args[i]`                                                                    | U-position                   | decline                           | The next option argument may be absent; nearby diagnostics, comparisons, defaults or converters deliberately handle that absence.                |
| commandLineParser.ts:2111:13  | `options[opt.name]`                                                          | U-table                      | decline                           | This indexed option target is a pure store, not an indexed read.                                                                                 |
| commandLineParser.ts:2281:57  | `jsonSourceFile.parseDiagnostics[0]`                                         | U-endpoint                   | decline                           | The conditional selects the optional first parse diagnostic; the returned error field already accepts undefined.                                 |
| commandLineParser.ts:2442:52  | `sourceFile.statements[0]`                                                   | U-endpoint                   | decline                           | The existing optional chain handles an empty JSON statement list.                                                                                |
| commandLineParser.ts:2468:38  | `sourceFile.statements[0]`                                                   | U-endpoint                   | decline                           | The existing optional chain handles an empty JSON statement list.                                                                                |
| commandLineParser.ts:2515:21  | `result[keyText]`                                                            | U-table                      | decline                           | This indexed target is a pure store, not an indexed read.                                                                                        |
| commandLineParser.ts:2690:29  | `computedOptions[option]`                                                    | U-table                      | assert                            | for-in enumerates populated entries in the compiler-created computedOptions table.                                                               |
| commandLineParser.ts:2691:34  | `computedOptions[option]`                                                    | U-table                      | assert                            | for-in enumerates populated entries in the compiler-created computedOptions table.                                                               |
| commandLineParser.ts:2693:17  | `impliedCompilerOptions[option]`                                             | U-table                      | decline                           | This indexed target is a pure store, not an indexed read.                                                                                        |
| commandLineParser.ts:2693:50  | `computedOptions[option]`                                                    | U-table                      | assert                            | for-in enumerates populated entries in the compiler-created computedOptions table.                                                               |
| commandLineParser.ts:2707:25  | `computedOptions[option]`                                                    | U-table                      | decline                           | The existing optional chain handles a dependency name absent from computedOptions.                                                               |
| commandLineParser.ts:2721:9   | `specs[0]`                                                                   | U-endpoint                   | decline                           | The equality test already accepts an absent first specification and preserves the existing branch result.                                        |
| commandLineParser.ts:2795:27  | `options[name]`                                                              | U-table                      | decline                           | The existing CompilerOptionsValue cast includes undefined; the optional option value is handled by its converter.                                |
| commandLineParser.ts:2901:24  | `allSetOptions[0]`                                                           | U-endpoint                   | assert                            | The nonempty allSetOptions guard selects its first remaining key before emitOption removes that key.                                             |
| commandLineParser.ts:2901:42  | `options[allSetOptions[0]]`                                                  | U-table                      | decline                           | emitOption accepts an optional option value and applies its existing default after selecting the populated key.                                  |
| commandLineParser.ts:2901:50  | `allSetOptions[0]`                                                           | U-endpoint                   | assert                            | The nonempty allSetOptions guard selects its first remaining key before emitOption removes that key.                                             |
| commandLineParser.ts:2933:24  | `options[setting]`                                                           | U-table                      | decline                           | The existing nullish default handles absence and must remain at this evaluation point.                                                           |
| commandLineParser.ts:2943:24  | `optionDeclarations.filter(c => c.name === settingName)[0]`                  | U-endpoint                   | decline                           | The following explicit Debug.fail handles a missing filtered option.                                                                             |
| commandLineParser.ts:2977:13  | `result[name]`                                                               | U-table                      | decline                           | This indexed target is a pure store, not an indexed read.                                                                                        |
| commandLineParser.ts:2979:17  | `options[name]`                                                              | U-table                      | decline                           | The existing CompilerOptionsValue cast includes undefined; the optional option value is handled by its converter.                                |
| commandLineParser.ts:3229:58  | `raw[prop]`                                                                  | U-table                      | decline                           | The raw JSON value is validated with null/array checks and its existing cast; malformed or absent values are handled nearby.                     |
| commandLineParser.ts:3230:25  | `raw[prop]`                                                                  | U-table                      | decline                           | The raw JSON value is validated with null/array checks and its existing cast; malformed or absent values are handled nearby.                     |
| commandLineParser.ts:3231:32  | `raw[prop]`                                                                  | U-table                      | decline                           | The raw JSON value is validated with null/array checks and its existing cast; malformed or absent values are handled nearby.                     |
| commandLineParser.ts:3268:13  | `options[option.name]`                                                       | U-table                      | decline                           | The explicit undefined test guards this optional option value and downstream type checks handle malformed values.                                |
| commandLineParser.ts:3269:27  | `options[option.name]`                                                       | U-table                      | decline                           | The explicit undefined test guards this optional option value and downstream type checks handle malformed values.                                |
| commandLineParser.ts:3295:9   | `(result ??= assign({}, options))[option.name]`                              | U-position                   | decline                           | This indexed target is a pure store, not an indexed read.                                                                                        |
| commandLineParser.ts:3313:9   | `(result ??= list.slice())[index]`                                           | U-position                   | decline                           | This indexed target is a pure store, not an indexed read.                                                                                        |
| commandLineParser.ts:3322:22  | `mapLike[key]`                                                               | U-table                      | decline                           | The array check and substitution helper explicitly accept absent map entries.                                                                    |
| commandLineParser.ts:3323:77  | `mapLike[key]`                                                               | U-table                      | decline                           | The array check and substitution helper explicitly accept absent map entries.                                                                    |
| commandLineParser.ts:3325:9   | `(result ??= assign({}, mapLike))[key]`                                      | U-position                   | decline                           | This indexed target is a pure store, not an indexed read.                                                                                        |
| commandLineParser.ts:3464:21  | `ownConfig.raw[propertyName]`                                                | U-table                      | decline                           | The inherited raw option is tested for presence and map accepts undefined; the result target is a pure store.                                    |
| commandLineParser.ts:3465:21  | `extendsRaw[propertyName]`                                                   | U-table                      | decline                           | The inherited raw option is tested for presence and map accepts undefined; the result target is a pure store.                                    |
| commandLineParser.ts:3466:21  | `result[propertyName]`                                                       | U-table                      | decline                           | The inherited raw option is tested for presence and map accepts undefined; the result target is a pure store.                                    |
| commandLineParser.ts:3466:48  | `extendsRaw[propertyName]`                                                   | U-table                      | decline                           | The inherited raw option is tested for presence and map accepts undefined; the result target is a pure store.                                    |
| commandLineParser.ts:3542:30  | `(value as unknown[])[index]`                                                | U-loop                       | decline                           | The unknown extends entry is deliberately checked with isString and invalid entries follow the diagnostic path.                                  |
| commandLineParser.ts:3551:25  | `(valueExpression as ArrayLiteralExpression                                  | undefined)?.elements[index]` | U-position                        | decline                                                                                                                                          | The optional syntax node is accepted by diagnostic conversion, which falls back to a compiler diagnostic. |
| commandLineParser.ts:3557:114 | `(valueExpression as ArrayLiteralExpression                                  | undefined)?.elements[index]` | U-position                        | decline                                                                                                                                          | The optional syntax node is accepted by diagnostic conversion, which falls back to a compiler diagnostic. |
| commandLineParser.ts:3592:69  | `rootCompilerOptions[0]`                                                     | U-endpoint                   | assert                            | rootCompilerOptions exists only after append adds a root option property, so its first property name is populated.                               |
| commandLineParser.ts:3592:203 | `rootCompilerOptions[0]`                                                     | U-endpoint                   | assert                            | rootCompilerOptions exists only after append adds a root option property, so its first property name is populated.                               |
| commandLineParser.ts:3613:17  | `currentOption[option.name]`                                                 | U-table                      | decline                           | The option target is a pure store; the raw JSON argument value is accepted by the converter, including absence.                                  |
| commandLineParser.ts:3785:13  | `(defaultOptions                                                             |                              | (defaultOptions = {}))[opt.name]` | U-table                                                                                                                                          | decline                                                                                                   | The option target is a pure store; the raw JSON argument value is accepted by the converter, including absence. |
| commandLineParser.ts:3785:90  | `jsonOptions[id]`                                                            | U-table                      | decline                           | The option target is a pure store; the raw JSON argument value is accepted by the converter, including absence.                                  |
| commandLineParser.ts:3887:120 | `valueExpression?.elements[index]`                                           | U-position                   | decline                           | The optional syntax node is accepted by diagnostic conversion, which falls back to a compiler diagnostic.                                        |
| commandLineParser.ts:4142:68  | `wildcardDirectories[existingPath]`                                          | U-table                      | decline                           | existingFlags is explicitly tested for undefined before comparison and replacement.                                                              |
| commandLineParser.ts:4144:21  | `wildcardDirectories[existingPath == undefined ? existingPath : path]`       | U-table                      | decline                           | This is a pure store or delete of a table entry, not an indexed read.                                                                            |
| commandLineParser.ts:4159:32  | `wildcardDirectories[path]`                                                  | U-table                      | decline                           | This is a pure store or delete of a table entry, not an indexed read.                                                                            |
| commandLineParser.ts:4185:33  | `match[0]`                                                                   | U-regex                      | assert                            | A successful wildcardDirectoryPattern.exec always populates match[0] with the entire match.                                                      |
| commandLineParser.ts:4186:19  | `match[0]`                                                                   | U-regex                      | assert                            | A successful wildcardDirectoryPattern.exec always populates match[0] with the entire match.                                                      |
| commandLineParser.ts:4248:21  | `extensionGroup[i]`                                                          | U-loop                       | assert                            | The bounded descending loop traverses the populated built-in extension group selected for this file.                                             |
| commandLineParser.ts:4269:17  | `out[key]`                                                                   | U-table                      | decline                           | The output target is a pure store and the input converter explicitly returns undefined for an absent option.                                     |
| commandLineParser.ts:4269:59  | `opts[key]`                                                                  | U-table                      | decline                           | The output target is a pure store and the input converter explicitly returns undefined for an absent option.                                     |

## Wave 4 site ledger

| File:line:column              | Class      | Decision | Invariant / decline reason                                                                                                              |
| ----------------------------- | ---------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| moduleNameResolver.ts:368:19  | U-table    | decline  | readPackageJsonField deliberately validates absent or malformed JSON fields with typeof before returning.                               |
| moduleNameResolver.ts:474:43  | U-table    | decline  | readPackageJsonTypesVersionPaths validates the returned paths with typeof and diagnoses absent or malformed version entries.            |
| moduleNameResolver.ts:954:59  | U-table    | decline  | The any-cast value is serialized by a helper that accepts undefined; this is not a required indexed value.                              |
| moduleNameResolver.ts:1255:80 | U-position | decline  | The equality comparison accepts an absent character and uses it to reject a directory boundary.                                         |
| moduleNameResolver.ts:1430:90 | U-table    | decline  | The enum-name diagnostic argument is optional and trace already accepts an absent name.                                                 |
| moduleNameResolver.ts:1435:94 | U-table    | decline  | The enum-name diagnostic argument is optional and trace already accepts an absent name.                                                 |
| moduleNameResolver.ts:2295:46 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:2351:54 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:2566:9  | U-endpoint | decline  | The equality test accepts absence for an empty module name and retains the unscoped-package path.                                       |
| moduleNameResolver.ts:2592:37 | U-parallel | decline  | A shorter candidate path legitimately has no component here; the comparison rejects the self-name match.                                |
| moduleNameResolver.ts:2630:26 | U-table    | decline  | The resulting mainExport is explicitly tested for truthiness before loading.                                                            |
| moduleNameResolver.ts:2712:24 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:2718:28 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:2724:28 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:2729:28 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:2820:43 | U-table    | decline  | The target loader accepts unknown, including undefined, and explicitly validates or rejects the target nearby.                          |
| moduleNameResolver.ts:3177:34 | U-table    | decline  | forEach accepts an absent substitution list; malformed path mappings preserve their existing resolution behavior.                       |
| moduleSpecifiers.ts:146:17    | U-position | decline  | The character comparison tests escape syntax and already handles an absent character without dereferencing it.                          |
| moduleSpecifiers.ts:332:12    | U-endpoint | decline  | The optional tuple result can be empty; the result[1] guard and optional kind contract handle absence.                                  |
| moduleSpecifiers.ts:332:33    | U-endpoint | decline  | The optional tuple result can be empty; the result[1] guard and optional kind contract handle absence.                                  |
| moduleSpecifiers.ts:332:62    | U-endpoint | decline  | The optional tuple result can be empty; the result[1] guard and optional kind contract handle absence.                                  |
| moduleSpecifiers.ts:801:22    | U-table    | decline  | Optional dependency fields are tested for presence and object type before enumeration.                                                  |
| moduleSpecifiers.ts:920:34    | U-endpoint | decline  | The optional first ambient-module candidate is tested for presence before dereference.                                                  |
| moduleSpecifiers.ts:928:35    | U-table    | assert   | for-in traverses the populated compiler path-mapping entries, whose substitution arrays are required by this iterator.                  |
| moduleSpecifiers.ts:1111:35   | U-table    | decline  | The export/import target helper accepts unknown and explicitly checks its type, preserving absent or malformed targets.                 |
| moduleSpecifiers.ts:1134:122  | U-table    | decline  | The export/import target helper accepts unknown and explicitly checks its type, preserving absent or malformed targets.                 |
| moduleSpecifiers.ts:1165:121  | U-table    | decline  | The export/import target helper accepts unknown and explicitly checks its type, preserving absent or malformed targets.                 |
| moduleSpecifiers.ts:1387:13   | U-endpoint | decline  | The existing switch default calls Debug.assertNever for an absent or invalid preferred ending; that failure handling remains unchanged. |
| moduleSpecifiers.ts:1411:38   | U-endpoint | decline  | The existing switch default calls Debug.assertNever for an absent or invalid preferred ending; that failure handling remains unchanged. |
| sys.ts:155:17                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:171:13                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:171:29                 | U-table    | decline  | The partial custom level may be absent; the existing                                                                                    |     | falls back to the default level. |
| sys.ts:171:53                 | U-table    | decline  | The level key is keyof Levels and addresses an already required declared property; no indexed-absence finding exists.                   |
| sys.ts:195:29                 | U-position | decline  | Polling queues intentionally contain holes, and the nearby presence check handles them.                                                 |
| sys.ts:200:13                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:209:13                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:215:13                 | U-position | decline  | Polling queues intentionally contain holes, and the nearby presence check handles them.                                                 |
| sys.ts:218:17                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:219:17                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:290:84                 | U-table    | decline  | The mapped polling-interval table declares every PollingInterval key as required; this read already has a required number type.         |
| sys.ts:328:21                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:332:53                 | U-table    | decline  | The mapped polling-interval table declares every PollingInterval key as required; this read already has a required number type.         |
| sys.ts:338:17                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:343:17                 | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:484:73                 | U-table    | decline  | The mapped polling-interval table declares every PollingInterval key as required; this read already has a required number type.         |
| sys.ts:712:81                 | U-position | decline  | The equality test accepts an absent boundary character to reject an unrelated directory.                                                |
| sys.ts:1566:24                | U-table    | decline  | The environment entry is optional and the existing                                                                                      |     | supplies the empty string.       |
| sys.ts:1796:29                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |
| sys.ts:1796:51                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |
| sys.ts:1801:34                | U-typed    | assert   | The byte-pair loop rounds Buffer length down to an even number and advances by two, so both bytes are within the dense Buffer.          |
| sys.ts:1802:21                | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:1802:33                | U-typed    | assert   | The byte-pair loop rounds Buffer length down to an even number and advances by two, so both bytes are within the dense Buffer.          |
| sys.ts:1803:21                | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                |
| sys.ts:1807:29                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |
| sys.ts:1807:51                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |
| sys.ts:1811:29                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |
| sys.ts:1811:51                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |
| sys.ts:1811:73                | U-typed    | decline  | The BOM length guard covers these bytes; equality checks already accept absence and no required-value diagnostic exists.                |

## Wave 5 site ledger

| File:line:column           | Expression                                                                  | Class      | Decision | Invariant / reason                                                                                                                                |
| -------------------------- | --------------------------------------------------------------------------- | ---------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| builder.ts:518:59          | `oldEmitSignature[0]`                                                       | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:626:57          | `state.affectedFiles[state.affectedFilesIndex - 1]`                         | U-position | decline  | The comparison intentionally accepts absence when there is no previous affected file.                                                             |
| builder.ts:646:38          | `affectedFiles[affectedFilesIndex]`                                         | U-loop     | assert   | The affected-file cursor is bounded by the dense affectedFiles array length before the file is read.                                              |
| builder.ts:1296:22         | `fileNames[fileId - 1]`                                                     | U-position | decline  | The debug equality assertion already handles an absent file-ID entry by reporting the mismatch.                                                   |
| builder.ts:1309:66         | `emitSignature[0]`                                                          | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:1413:22         | `root[root.length - 1]`                                                     | U-endpoint | assert   | The preceding empty-root return leaves a populated last entry in the dense root list.                                                             |
| builder.ts:1416:31         | `last[1]`                                                                   | U-position | decline  | The isArray branch selects a required start/end tuple member, already typed without indexed absence.                                              |
| builder.ts:1416:62         | `last[1]`                                                                   | U-position | decline  | This tuple member is a pure store, not an indexed read.                                                                                           |
| builder.ts:1419:28         | `root[root.length - 2]`                                                     | U-endpoint | assert   | The preceding length-one return leaves at least two populated root entries before reading the penultimate entry.                                  |
| builder.ts:1423:9          | `root[root.length - 2]`                                                     | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                          |
| builder.ts:1447:17         | `(result \|\|= {})[name]`                                                   | U-position | decline  | The indexed target is a pure store, not an indexed read.                                                                                          |
| builder.ts:1449:21         | `options[name]`                                                             | U-table    | decline  | The option converter accepts optional compiler-option values, including undefined.                                                                |
| builder.ts:1552:62         | `array[i]`                                                                  | U-loop     | assert   | The forward loop is bounded by the dense diagnostic-chain array length.                                                                           |
| builder.ts:1631:82         | `DiagnosticCategory[diagnostic.category]`                                   | U-table    | decline  | The enum lookup is an optional serialized diagnostic argument and does not require an indexed assertion.                                          |
| builder.ts:1921:38         | `sourceFiles[0]`                                                            | U-endpoint | assert   | The declaration emit callback asserts exactly one source file before either read of its first element.                                            |
| builder.ts:1953:42         | `sourceFiles[0]`                                                            | U-endpoint | assert   | The declaration emit callback asserts exactly one source file before either read of its first element.                                            |
| builder.ts:1974:113        | `oldSignatureFormat[0]`                                                     | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2242:51         | `value[1]`                                                                  | U-position | decline  | The optional pending-emit tuple member is deliberately handled by the existing                                                                    |     | fallback. |
| builder.ts:2299:40         | `value[0]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2302:31         | `value[1]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2302:45         | `value[1]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2305:25         | `value[1]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2318:170        | `value[0]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2359:16         | `filePaths[fileId - 1]`                                                     | U-position | assert   | Serialized file IDs are one-based positions allocated from the same populated file-name table.                                                    |
| builder.ts:2363:16         | `filePathsSetList[fileIdsListId - 1]`                                       | U-position | assert   | Serialized list IDs are one-based positions allocated from the same populated file-ID-list table.                                                 |
| builder.ts:2384:53         | `value[0]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2384:64         | `value[1]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2390:75         | `value[0]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2390:95         | `value[1]`                                                                  | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2408:29         | `program.fileNames[index]`                                                  | U-parallel | assert   | The serialized fileInfos and fileNames tables share the same dense file-ID ordering.                                                              |
| builder.ts:2412:29         | `program.root[rootIndex]`                                                   | U-loop     | assert   | The root cursor is checked against the dense serialized root list length before its current entry is read.                                        |
| builder.ts:2415:21         | `current[0]`                                                                | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2415:55         | `current[1]`                                                                | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2417:25         | `current[1]`                                                                | U-position | decline  | The discriminated serialized value has a required tuple member at this constant position, already typed without indexed absence.                  |
| builder.ts:2431:30         | `program.fileNames[root - 1]`                                               | U-position | assert   | A resolved-root file ID addresses its populated entry in the serialized file-name table.                                                          |
| watch.ts:137:9             | `diagnostics[0]`                                                            | U-position | decline  | The indexed target is a pure store, not an indexed read; no initializer is added.                                                                 |
| watch.ts:139:9             | `diagnostics[0]`                                                            | U-position | decline  | The indexed target is a pure store, not an indexed read; no initializer is added.                                                                 |
| watch.ts:287:32            | `nonNilFiles[0]`                                                            | U-endpoint | decline  | The first-file presence guard explicitly handles empty or absent error entries.                                                                   |
| watch.ts:287:73            | `nonNilFiles[0]`                                                            | U-endpoint | decline  | The first-file presence guard explicitly handles empty or absent error entries.                                                                   |
| watch.ts:291:26            | `filesInError[0]`                                                           | U-endpoint | decline  | The first-file presence guard explicitly handles empty or absent error entries.                                                                   |
| watch.ts:310:59            | `value[1]`                                                                  | U-position | decline  | The error-count pair has a required second tuple member, already typed without indexed absence.                                                   |
| watch.ts:313:37            | `headerRow.split(" ")[0]`                                                   | U-endpoint | assert   | String.split always returns at least one populated string, including for an empty header.                                                         |
| watch.ts:423:27            | `configFile.configFileSpecs.validatedFilesSpecBeforeSubstitution[index]`    | U-parallel | decline  | This optional-result helper returns string or undefined and already accepts absence at the matched-spec position.                                 |
| watch.ts:442:27            | `configFile.configFileSpecs.validatedIncludeSpecsBeforeSubstitution[index]` | U-parallel | decline  | This optional-result helper returns string or undefined and already accepts absence at the matched-spec position.                                 |
| watch.ts:498:56            | `program.getRootFileNames()[reason.index]`                                  | U-position | assert   | A RootFile include reason stores the index allocated from this program root-file-name array.                                                      |
| watch.ts:519:62            | `program.getResolvedProjectReferences()?.[reason.index]`                    | U-position | decline  | The existing Debug.checkDefined handles absent project-reference entries at this indexed read.                                                    |
| watch.ts:544:151           | `options.lib[reason.index]`                                                 | U-position | assert   | A LibFile include reason with an index records the populated compilerOptions.lib entry that introduced this library.                              |
| watchUtilities.ts:736:13   | `factory[key]`                                                              | U-table    | decline  | The key is keyof WatchFactory and addresses a required declared watcher method, already typed without indexed absence.                            |
| watchUtilities.ts:811:14   | `plainInvokeFactory[key]`                                                   | U-table    | decline  | The key is keyof WatchFactory and addresses a required declared watcher method, already typed without indexed absence.                            |
| watchUtilities.ts:815:120  | `args[0]`                                                                   | U-position | decline  | Callback tuples always supply a file name at position zero; their optional second event argument is handled by the existing undefined comparison. |
| watchUtilities.ts:815:131  | `args[1]`                                                                   | U-position | decline  | Callback tuples always supply a file name at position zero; their optional second event argument is handled by the existing undefined comparison. |
| watchUtilities.ts:815:155  | `args[1]`                                                                   | U-position | decline  | Callback tuples always supply a file name at position zero; their optional second event argument is handled by the existing undefined comparison. |
| resolutionCache.ts:273:22  | `pathComponents[0]`                                                         | U-endpoint | assert   | The preceding length-at-most-one return guarantees a populated root component at position zero.                                                   |
| resolutionCache.ts:275:9   | `pathComponents[0]`                                                         | U-endpoint | decline  | The root-character equality comparison accepts absence without dereferencing the indexed result.                                                  |
| resolutionCache.ts:277:9   | `pathComponents[1]`                                                         | U-position | assert   | The earlier length-at-most-one return guarantees a populated second path component.                                                               |
| resolutionCache.ts:287:10  | `pathComponents[indexAfterOsRoot]`                                          | U-position | assert   | The initial length guard and the length-two UNC return leave a populated component at indexAfterOsRoot.                                           |
| resolutionCache.ts:293:9   | `pathComponents[indexAfterOsRoot]`                                          | U-position | assert   | The initial length guard and the length-two UNC return leave a populated component at indexAfterOsRoot.                                           |
| resolutionCache.ts:333:13  | `fileOrDirComponents[i]`                                                    | U-parallel | decline  | The path-component equality comparison already accepts absence and rejects a nonmatching prefix.                                                  |
| resolutionCache.ts:333:40  | `dirComponents[i]`                                                          | U-parallel | decline  | The path-component equality comparison already accepts absence and rejects a nonmatching prefix.                                                  |
| resolutionCache.ts:426:17  | `dirPathComponents[i]`                                                      | U-parallel | decline  | A shorter root path legitimately has no component at this position; equality detects the first divergent ancestor.                                |
| resolutionCache.ts:426:42  | `rootPathComponents[i]`                                                     | U-parallel | decline  | A shorter root path legitimately has no component at this position; equality detects the first divergent ancestor.                                |
| resolutionCache.ts:451:25  | `dirPathComponents[lastNodeModulesIndex + 1]`                               | U-position | assert   | The node_modules index is present and its package-component index is bounded by the component-array length.                                       |
| resolutionCache.ts:795:58  | `newFile.packageJsonLocations[i]`                                           | U-loop     | assert   | The expected count is this file packageJsonLocations length and the loop cursor is bounded by that count.                                         |
| resolutionCache.ts:799:61  | `existing[i]`                                                               | U-loop     | assert   | The forward loop is bounded by the dense existing affecting-location array length.                                                                |
| resolutionCache.ts:1619:86 | `locationPath[dirPath.length]`                                              | U-position | decline  | The separator equality comparison already accepts absence and rejects an unrelated location prefix.                                               |
| tsbuildPublic.ts:334:53    | `result[option.name]`                                                       | U-table    | decline  | The indexed target is a pure store, not an indexed read.                                                                                          |
| tsbuildPublic.ts:334:75    | `buildOptions[option.name]`                                                 | U-table    | decline  | The copied compiler option may explicitly be undefined; this is an optional-option contract.                                                      |
| tsbuildPublic.ts:737:37    | `buildOrder[buildOrder.length - 1]`                                         | U-endpoint | decline  | The existing debug equality assertion handles absence by checking the requested final project.                                                    |
| tsbuildPublic.ts:1213:25   | `buildOrder[projectIndex]`                                                  | U-loop     | assert   | The build-order cursor is bounded by the dense buildOrder array length before reading the project.                                                |
| tsbuildPublic.ts:1905:29   | `buildOrder[index]`                                                         | U-loop     | assert   | The build-order cursor is bounded by the dense buildOrder array length before reading the project.                                                |

## Wave 6 site ledger

| File:line:column                | Expression                | Class      | Decision | Invariant / reason                                                                                                  |
| ------------------------------- | ------------------------- | ---------- | -------- | ------------------------------------------------------------------------------------------------------------------- |
| expressionToTypeNode.ts:354:35  | `node.typeArguments[0]`   | U-position | decline  | The existing visitNode overload accepts an absent type argument; no required indexed-value contract exists.         |
| expressionToTypeNode.ts:356:31  | `node.typeArguments[1]`   | U-position | decline  | The existing visitNode overload accepts an absent type argument; no required indexed-value contract exists.         |
| expressionToTypeNode.ts:1272:95 | `fn.parameters[0]`        | U-endpoint | assert   | isJSDocConstructSignature returns true only when a populated first parameter has the identifier name new.           |
| executeCommandLine.ts:408:30    | `inverted[value]`         | U-table    | decline  | The existing                                                                                                        |     | = initializes an absent synonyms array before push; its indexed target is a compound store with explicit absence handling. |
| executeCommandLine.ts:439:9     | `lines[lines.length - 2]` | U-endpoint | decline  | The newline comparison accepts absence when no option output populated the preceding line.                          |
| executeCommandLine.ts:746:39    | `commandLineArgs[0]`      | U-endpoint | assert   | The nonempty command-line length guard guarantees the first argument for all three reads in the build-command test. |
| executeCommandLine.ts:747:29    | `commandLineArgs[0]`      | U-endpoint | assert   | The nonempty command-line length guard guarantees the first argument for all three reads in the build-command test. |
| executeCommandLine.ts:747:54    | `commandLineArgs[0]`      | U-endpoint | assert   | The nonempty command-line length guard guarantees the first argument for all three reads in the build-command test. |

## Whole-file closure: watchUtilities.ts

Four findings become zero; the fair census is 374 to 370 with no shifted errors.
The same 78-root census now counts 40 whole files at zero. See
[the watcher proof](closure-watchUtilities/README.md) and its ledger entries in
closure-sites.json. Default oracle: 106,367 passing, zero failing, empty baseline
diff; all 26 emitted outputs and CRLF counts unchanged, second run zero edits.
All eight type contract removal guards, the key-flow mutant and the ! to ?? 0
emission/occurrence mutant fail as required.

## Whole-file closure: tracing.ts remainder

The private typesPath undefined contract removes one finding, 6 to 5; the fair
whole-tree census is 370 to 369, still 40 whole files at zero. This file is not
counted as zero. [The tracing proof](closure-tracing/README.md) lists every
remaining finding and its reason, as does closure-declined.json. Default oracle:
106,367 passing, zero failing, empty baseline diff. All 26 emitted outputs and
CRLF counts remain unchanged; second run zero edits; declaration/census and
! to ?? 0 mutants fail. The requested six-file pass closes builderState.ts,
executeCommandLine.ts, moduleSpecifiers.ts and watchUtilities.ts completely;
watch.ts retains two unsanctioned public-host declaration findings. See the
[remaining-file roadmap](closure-frontier.md) and closure-frontier.json for every
remaining owned diagnostic on the current all-code meter. The final emitted
proof compares directly with untouched input, independent of the adapter.

## Owner handoffs: parser, decorator utilities and comment emitter at zero

The merged 86cc9b7 tree has parser.ts **1 -> 0**,
transformers/utilities.ts **3 -> 0** and factory/emitNode.ts **2 -> 0**,
with truthful types.ts owner unions. AutoGenerateInfo reduces nodeFactory **4 -> 2**.
Fair all-code count **329 -> 321**, original whole files **50 -> 53 of 78**,
no new findings, byte-identical JavaScript, CRLF/idempotence and a green default
oracle. [Complete handoff proof](owner-handoffs/README.md) records the exact
two new AmdDependency.name and CommentRange.hasTrailingNewLine API unions,
existing sanctions, all mutants and upstream notes. RawSourceMap.sourcesContent
is deferred: its union alone fails the stock build until partition 33 widens its
private storage and setter parameter. Sourcemap.ts is still one TS2345;
no zero is claimed for it or nodeFactory.ts.

## Resumed closure: sanctioned watch host owners

On the pushed handoff batch, watch.ts is **2 -> 0**, whole-tree findings
**321 -> 314** with no new findings, and original whole files **53 -> 54 of 78**.
[The resumed proof](resumed-watch/README.md) records the 15 owning declarations,
the historical 15 local helper views (superseded by the declaration correction below), 11 exact public host owners, and all mutants.
Default oracle: **106,367 passing, empty baseline diff**. Both newly sanctioned
handoff API lines and the existing 20/40/70 exceptions are checked mechanically.
Tracing already uses adaptation 47 and retains exactly four Node host bindings;
performanceCore remains skipped. closure-declined.json is current and
resumed-resolved.json records the resolved historical declines.

## Public method restoration, 06:35 ruling

The current method-restoration wave supersedes the historical watch.ts closure.
Ten public owners are restored byte for byte to their original MethodSignature:
CompilerHost.getDefaultLibLocation, createHash and readDirectory;
ModuleResolutionHost.trace, directoryExists, getDirectories and realpath;
ProgramHost.createHash, realpath and getEnvironmentVariable. The ledger records
each restoration and the adapter accepts only the original method or the exact
previous property spelling; it plans every file before any write.

BuilderProgramHost.createHash was a **property upstream**, not a method. Its
sanctioned property union remains, as do all property-form handoffs. The four
internal host owner edits are outside the ten public-method restorations.

Both watch.ts object-literal findings are declined. createProgramHost returns
the same object through createWatchCompilerHostOfConfigFile /
createWatchCompilerHostOfFilesAndCompilerOptions and through the public
createSolutionBuilderHost / createSolutionBuilderWithWatchHost factories.
createCompilerHostFromProgramHost is consumed by createWatchProgram and
createSolutionBuilderState; both pass its compilerHost to an injected
CreateProgram callback. Neither boundary restricts reflection by the caller.
Following every arbitrary callback consumer is impossible, so presence cannot
be proved unobservable. An actual public Node consumer is a counterexample:
with System.createHash absent, both returned/injected objects own createHash
with value undefined. Omitting it changes in, hasOwnProperty, Object.keys,
spread, for...in and Object.assign. No object-literal rewrite is made.

presence-review.cjs resolves producer and forwarding-function references by
stock 6.0.3 symbols across src, inventories related host locals and potential
reflection/forwarding statements, then runs that counterexample against the
built compiler. This is evidence for **declining**, not a claim that escaped
objects have a closed, fully enumerated consumer set. The absence assertions
in previous waves are unchanged.

The API proof reconstructs only sanctioned property/type edits from pristine
API owners, including adaptation 75's sole JsonSourceFile property. It validates
all ten restored source methods against their original signatures; none is an
allowed API edit. Proof results and the lane verdict are recorded in
proof/method-restoration/.

Method-restoration proof: [full report](proof/method-restoration/README.md).
Default oracle passes 106,367 tests with an empty baseline diff. The explicit
three-property lane manifest passes; the supplied default lane manifest still
rejects exactly those retained sanctioned owners. watch.ts is 0 -> 2, the only
file leaving zero; original zero files are 55 -> 54 of 78. All 13 mutants pass.

## Fresh composed proof for b5w3ycg

Measured on main `d0c13607bfb1228c68d41c5f1e129dfc84dbcce1` plus the
32 correction and 91 owner-pin correction. [Results](proof/directory-exists/results.json)
record full apply, a byte-identical full-apply replay, zero-edit/zero-write
adapter reruns, the 27-file two-comment-setting JavaScript proof and its twenty
refusal fixtures, the existing semver/binder mutants, both 79-root whole-program
type checks exiting zero, the unchanged public declarations, the lane PASS and
all 106,367 test identities matching main. Shard generation and the requested
Go lane fixtures pass. No other adapter or sanctioned API record was edited.

The first-error censuses ran in sequence with LATENT_FULL=0 and
LATENT_ASSERT_NO_OUTPUT=1. Both contain 79 files and zero checker diagnostics.
Unique Refused findings are 4,294 to 4,279; NotYet findings are 559 to 560.
Exactly the fifteen cast sites disappear. The one new site is
moduleNameResolver.ts:674:21: a dictionary member narrowed to an array without
an element-checked view. [The full delta](proof/directory-exists/census-delta.json)
retains the baseline and current stops, attempting units and exact diagnostic text.

All rows below are in moduleNameResolver.ts. Some units retain an earlier stop
they already had before the cast was reached. "No recorded stop" is an isolated
census-unit observation, not a whole-program native compilation claim. The
primaryLookup row is measured within the resolveTypeReferenceDirective unit.

| Baseline call line | Enclosing function                            | Bare call                                                            | Unit's current stop                                                                      |
| ------------------ | --------------------------------------------- | -------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| 670                | resolveTypeReferenceDirective / primaryLookup | `directoryProbablyExists(typeRoot, host)`                            | NotYet 674:21: a dictionary member narrowed to an array without an element-checked view  |
| 1625               | tryLoadModuleUsingRootDirs                    | `directoryProbablyExists(containingDirectory, state.host)`           | NotYet 1583:10: a dictionary member narrowed to an array without an element-checked view |
| 1644               | tryLoadModuleUsingRootDirs                    | `directoryProbablyExists(baseDirectory, state.host)`                 | NotYet 1583:10: a dictionary member narrowed to an array without an element-checked view |
| 1668               | tryLoadModuleUsingBaseUrl                     | `directoryProbablyExists(getDirectoryPath(candidate), state.host)`   | NotYet 1657:11: destructuring a value                                                    |
| 1993               | nodeLoadModuleByRelativeName                  | `directoryProbablyExists(parentOfCandidate, state.host)`             | No recorded stop (attempted)                                                             |
| 2008               | nodeLoadModuleByRelativeName                  | `directoryProbablyExists(candidate, state.host)`                     | No recorded stop (attempted)                                                             |
| 2136               | tryAddingExtensions                           | `directoryProbablyExists(directory, state.host)`                     | No recorded stop (attempted)                                                             |
| 2468               | getPackageJsonInfo                            | `directoryProbablyExists(packageDirectory, host)`                    | NotYet 2449:9: a call through ?. (an optional call)                                      |
| 2528               | loadNodeModuleFromDirectoryWorker             | `directoryProbablyExists(getDirectoryPath(packageFile), state.host)` | NotYet 2519:13: an optional chain longer than one step                                   |
| 2529               | loadNodeModuleFromDirectoryWorker             | `directoryProbablyExists(candidate, state.host)`                     | NotYet 2519:13: an optional chain longer than one step                                   |
| 3066               | loadModuleFromImmediateNodeModulesDirectory   | `directoryProbablyExists(nodeModulesFolder, state.host)`             | No recorded stop (attempted)                                                             |
| 3081               | loadModuleFromImmediateNodeModulesDirectory   | `directoryProbablyExists(nodeModulesAtTypes, state.host)`            | No recorded stop (attempted)                                                             |
| 3159               | loadModuleFromSpecificNodeModulesDirectory    | `directoryProbablyExists(packageDirectory, state.host)`              | NotYet 3103:26: an optional chain longer than one step                                   |
| 3192               | tryLoadModuleUsingPaths                       | `directoryProbablyExists(getDirectoryPath(candidate), state.host)`   | No recorded stop (attempted)                                                             |
| 3336               | resolveFromTypeRoot                           | `directoryProbablyExists(typeRoot, state.host)`                      | NotYet 3333:10: a dictionary member narrowed to an array without an element-checked view |

The public files are 593,502-byte typescript.d.ts and 866-byte tsserverlibrary.d.ts;
both are byte-identical before/after. The lane has 106,366 passing, one sanctioned
Public APIs failure and zero pending. XML identity comparison decoded control-character references reversibly. Raw logs
and raw census streams remain under /workspace/scratch with the adapt32-91 prefix.

The separate requested inventory is /workspace/scratch/remaining-whole-file-pins.md:
90-void-widening still pins seven complete files, and 92-tty-host-results and
93-builtin-imports each pin sys.ts. None was changed.

## symbolWalker record id tables, b5w3ycg

Ledger: Adamic ruling b5w3ycg, Nov 7 00:55Z, road (b). JavaScript-changing.
32 owns the visitedTypes[type.id] and visitedSymbols[symbolId] test/store pins,
so this amendment changes both private tables to MapLike records and clears
them in place by deletion in both finally blocks. The clear import leaves and
a type-only MapLike import enters. Existing id reads, tests, stores, accept
callbacks and traversal order stay at their original points. 30 owns the
paired record-only getOwnValues parameter and direct checked indexed read.

record-tables-owners.json pins the complete nested getSymbolWalker owner and
its single namespace import before and after, including both the pre-43 void
and completed undefined return phases. Partial table/import/cleanup changes
refuse. Four introduced pure-delete operands join the complete indexed-read
inventory. No new assertion or default is applied to table tests or stores.
The emitter proof independently applies only the six listed literal changes
before comparing the remaining JavaScript bytes. Production CRLF is retained;
the measured walker copy used LF, with identical normalized source and emit.

The prior measurement stop was resolved by the user's explicit acceptance:
public typescript.d.ts and tsserverlibrary.d.ts must remain byte-identical;
typescript.internal.d.ts may change only getOwnValues's declaration and any
surfaced internal table types. See RECORD-TABLES-PROOF.md for final receipts.
