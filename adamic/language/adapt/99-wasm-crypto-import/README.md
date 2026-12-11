# 99-wasm: a qualified crypto namespace import

Task #redxes2, head 1.

The main base is `a0ba9dd52b23326880b16a7898d446597cfb5a88`. Both control and after observations
are fresh on that base; no previous control is reused. Upstream is TypeScript
6.0.3, `050880ce59e30b356b686bd3144efe24f875ebc8`, with every current main
adaptation applied before this one. Platforms and Adamic approved the
JavaScript change on November 3.

## Purpose and exact edit

The original `_crypto` local can be undefined when requiring crypto fails.
The Node host's hash stores test that local, choosing SHA-256 or djb2. Adamic
does not admit a namespace used as a value, including those tests. This
adaptation makes the binding a qualified namespace import, whose one remaining
use is its `createHash` member:

```ts
import * as _fs from 'node:fs';
import * as _path from 'node:path';
import * as _os from 'node:os';
import * as _crypto from 'node:crypto';
```

Only the last import is added. The comment about reduced Node installations,
`let _crypto: typeof import("crypto") | undefined;` and its complete try/catch
are removed. The two stores become:

```ts
createHash: createSHA256Hash,
createSHA256Hash,
```

`_crypto!.createHash("sha256")` becomes `_crypto.createHash("sha256")`.
The shorthand typechecks against 98-e's property type; no explicit-property
fallback was needed. The interface remains byte-for-byte as main leaves it:

```ts
createSHA256Hash?: { createSHA256Hash(data: string): string; }["createSHA256Hash"] | undefined;
```

This is the intended JavaScript change: the built CommonJS compiler requires
crypto at module scope instead of inside getNodeSystem. On this Node, crypto
is present and both original conditional stores take their first arm. A Node
built without crypto now fails during module evaluation instead of falling
back to djb2. No other require, source-map-support, plugin load, inspector,
__filename or __dirname is changed. The djb2 function itself is untouched.
Fixture 21, status.json, the meter and owners.json are not part of this head.

## Order and the earlier reader

Main already has `94-axolotl-property-read`; the new directory is deliberately
`99-wasm-crypto-import`. It sorts after `99-correctness-axolotl-i`, last of all.
`apply.py:272` sorts the directories and its sole non-setup adapter
loop at lines 315-321 runs each once. There is no
post-adaptation second pass. The separate 00-setup diagnostic generation runs
before the pristine snapshot. The build path starts with a fresh pinned clone;
restoring a prepared product does not run adapters again. `order.json` records
the complete order and the AST-checked loop locations. No later reader of these
crypto expressions or automatic rerun of 98-e was found in the apply/lane path.

Records this page linked were removed from the tree on Dec 7 and Dec 9 and are kept in git history before those dates.

98-e is a reader of the line this adapter removes: its store guard at
`adamic/language/adapt/98-axolotl-e/adapt.cjs:141` requires exactly
`createSHA256Hash: _crypto ? createSHA256Hash : undefined`. It passes during
the full official apply, before this edit. Rerunning 98-e alone on this output
intentionally exits 1:

```text
the nodeSystem store: want one, got 0

0 !== 1
```

That is its input moving, not a bug in its guard. It writes no source on the
failed rerun; the complete source check passes afterwards. `earlier-reader.md`
retains the command and exact red. No earlier adapter was modified.

## Scoped pins

This guard-only follow-up is based on main
`4b8634a4a498a39d254ee8c325eb2711f84359d9`. Correctness's 99j narrows a statement
in invokeCallbacks, outside the crypto owner; a whole-file pin stopped that
independent edit. Following 95-checker-axolotl-a's re-cut in main 4b8634a4,
targets.json now pins getNodeSystem's FunctionDeclaration.getText(file) and
the top-level node: imports' getText joined by LF in source order. Done follows
the owner hash, and both planned after hashes must match. Every edit must be
inside the owner, except the single insertion at the os import's end. The
binding, virtual-program, parse and source-changed checks remain unchanged.

Both fresh official applies exit 0. All 746 resulting source files are
byte-identical; sys.ts remains the landed a2f6e3d1 output,
`a52755b55d8998df5fd5045fc0418c33bc7496502a131116a00d9bb4bc04b273`.
A zero-file rerun preserves bytes and mtime. The original full oracle evidence
below therefore stands; neither full oracle was rerun. A fresh upstream build,
harness build and actual stage3-lane-file-000 unit pass (6/0/0).

scoped-results.json records the four hashes and unit line. The exact 99j-shaped
foreign edit passes with identical owned hashes. Owner/import mutations fail
before writing. A broken adapter's extra callback edit fails only the new span
assertion, as its disabled-assertion control proves. See foreign-edit.mutant.md,
edit-span.mutant.md and moved-target.mutant.md. To reproduce, apply the unchanged
base into CRYPTO_SCOPED_SCRATCH/main, then run proofs/scoped.py from this checkout
with fresh scratch and the pinned parser. scoped-main-commands.json and
scoped-commands.json retain commands, exits, bounds and wall times.

## Complete guards and source proof

The adapter keeps 93's validate-before-write discipline and single conditional
write. The current owner/import pins are described under Scoped pins below.
The original full-file observations below describe the emitted bytes, rather
than current guard inputs; the input is the final official main sys.ts,
including 98-e and 99-i:

- Before: `f9ff61b6a486c60e6738b334fe2e483ced5e53bfb2e462fadc4bdc9749d25336`.
- After: `a52755b55d8998df5fd5045fc0418c33bc7496502a131116a00d9bb4bc04b273`.

The checker resolves all five original references to the one local let: two
assignments, two conditions and the checked receiver. It rejects any other
identifier declaration named `_crypto` anywhere in sys.ts. Before the sole
possible write, a separate virtual program resolves every remaining use to
the namespace import: exactly one qualified property-access receiver, no bare
namespace value and no competing declaration. The SHA-256 call and its argument
are pinned too. A rerun reports zero files and preserves bytes and nanosecond
mtime. A changed byte inside getNodeSystem is rejected before writing, also
preserving the mutant's bytes and mtime.

`bindings.cjs` independently binds both trees and plants a module collision,
an enclosing parameter shadow and a bare namespace value. These negative
programs bypass the scoped digest guard, so it cannot mask a broken binding
check. All three are caught. The separate retained-ternary mutant changes the
actual after source, invokes that same semantic guard without its digest gate,
and is rejected as `collision or bare namespace use: _crypto`. It is restored
in finally.

`TestCryptoSourceScope` inventories all 746 source files; only sys.ts changes.
Independently undoing the import, complete optional-load block and three hash
expressions restores the exact before bytes, including CRLF. Both comments-kept
and comments-removed transpile comparisons independently undo only the new
import, removed load block and two hash stores; the non-null assertion erases.
`source.diff` is an LF-normalized display, not the byte proof.

The erased-type scope mutant adds null to clearTimeout's private ambient
parameter type. It passes both JavaScript comparisons, then fails the exact
source undo proof. An unrelated runtime width fallback edit also fails scope.
The moved-target, three binding, retained-ternary and baseline-line negatives
all run independently. Every on-disk mutant is restored; each `.mutant.md`
names its command, exact red and catching check.

## Official table and upstream builds

The official apply exits 0 on both separate pristine trees. Its generated
reports are retained in proofs/; main's committed `adamic/language/patch-set.md` and all
lane plan files are untouched. No table was hand-merged.

| Tree or row               | Files | Added | Removed |
| ------------------------- | ----: | ----: | ------: |
| Main control total        |    95 |  6024 |    5731 |
| 99-wasm-crypto-import row |     1 |     4 |      11 |
| With adaptation total     |    95 |  6028 |    5742 |

Both upstream `npm run build` commands exit 0: control
26.039 seconds, after 24.015 seconds.
Public `typescript.d.ts` is byte-identical: 593,502 bytes,
SHA-256 `c4edc2ad37cf1afeb4704ccb4bacf7c76b9f538a8e5685e4b276e2e7dd52796b`.

## Full serial oracles

These are two fresh full observations on current main, control first and after
second. They use 92's driver through the shared, unmodified runner: all runners,
no test filter, `--workers 8 --limit-seconds 1800`, a 2,400-second outer bound and
`NODE_OPTIONS=--max-old-space-size=3072`. No other build/test workload runs beside
either suite. The stock generated, untracked .parallelperf.json is reset first.
Before each suite, clean file-cache pages of finished task artifacts are released
without changing their bytes. Every cgroup memory-event counter must remain
unchanged, and the run stops below 3 GiB free disk. No guard is weakened.

| Oracle                     | Passing | Sanctioned API failure | Pending | Wall seconds |
| -------------------------- | ------: | ---------------------: | ------: | -----------: |
| Current main control       |  106366 |                      1 |       0 |      345.003 |
| With 99-wasm-crypto-import |  106366 |                      1 |       0 |      347.139 |

The actual unmodified `go/progress/lane/check.py` CLI prints this for each:

```text
PASS stage3 landing lane [causes: timeout=0, baseline-content=1, baseline-missing=0, exception=0, other=0]
```

Raw oracle exit is 1 only for main's sanctioned public API baseline test.
The current unchanged normalizer accepts 266 declarations.
The complete baseline.diff is byte-identical: 69,407 bytes,
SHA-256 `dade0a0d86d5f2ba9de4b812f1aa22e16a5c4d1121f488b1a31f7e30ad14f40f`. The public declaration bytes still match.
Appending an extra line makes the same real lane CLI fail its exact baseline
byte check. Restoring those bytes returns PASS, without another suite or a
changed sanction. Both accepted observations leave memory.events unchanged;
minimum free disk is 19.73 GiB. Both trees fit, so neither oracle tree had
to be deleted between observations. Afterwards, the entire source scope,
both transpile comparisons and a zero-write adapter rerun pass again.

## Built Node and incremental witnesses

Each real built tsc.js compiles the same small strict project. stdout, stderr,
exit code, emitted JavaScript and declarations are byte-identical. The project
is then built fresh with `--incremental` by each compiler. A common symlink and
Node's `--preserve-symlinks --preserve-symlinks-main` keep the compiler/lib paths
identical; only the target of that symlink changes between the two untouched
built trees. Outputs and metadata are removed before each run, so the second
cannot reuse the first. No metadata is normalized after compilation.
All recorded file versions are SHA-256, and raw .tsbuildinfo bytes match:
10,456 bytes, SHA-256 `5d36280fdfea10ea7d195d0049f98aa922398195aa38d67e8f7066a21b425f2b`.
This exercises sys.createHash, rather than just comparing a non-incremental emit.

Separate Node processes intercept Module._load while loading each actual built
typescript.js, then restore the loader. Main's crypto require has getNodeSystem
on its stack; the after require is at module scope with no getNodeSystem frame.
Upstream's CommonJS bundler emits the builtin specifier as bare `crypto`;
the source retains `node:crypto`. Full commands, stacks and compiler outputs
are in built-witness.json and its compressed raw log.

## Reproduction and retained evidence

Use Node v24.19.0, the pinned adamic/language/api install, the usual go-run refusal wrapper
and a TypeScript checkout at the source pin. Set ADAMIC_TYPESCRIPT_SOURCE to it,
NODE_PATH to adamic/language/api/node_modules, and CRYPTO_PROOF_SCRATCH to a fresh directory
(default /workspace/scratch/wasm-crypto-proof). Install adamic/language/api with its lockfile.
Use `proofs/control.py` to make a detached main source worktree at the recorded
base and run its official apply into SCRATCH/control, recording bounded commands.
Then run `proofs/prepare.py`: it pins the independently planned before/after
bytes, runs the complete official after apply, guards, source and transpile
checks, mutants and both upstream builds. It never copies the generated table
over main's committed report.

Run `node proofs/built-witness.cjs CONTROL AFTER PROJECT OUTPUT_JSON`, then
`proofs/oracles.py` on a quiet box, followed by `proofs/archive.py`. Paths above
are relative to this adaptation directory. commands.json retains exact argv,
limits, exits and times for the accepted preparation and built witness; oracle
JSON retains every phase and the complete verdict. The evidence is fresh, not
cached test success. All raw logs are gzip-compressed under proofs/logs, as in
92 and 93. The adapter directory is the entire repository diff; no shared lane,
oracle, fixture, meter, owners map or committed patch table is edited.

## 995spev timer amendment, Nov 13

The whole getNodeSystem before/after pins now include 93's concrete timer
forwarding arrows. They forward the optional label and opaque unknown handle
under Adamic's 05:48Z contract. This adapter's crypto transformation is unchanged.

## Require result amendment (#baobab item 9)

Type-only, Nov 14, 2026. The nodeSystem `require` arrow now declares
`: ModuleImportResult`, checking each return directly against that union. No
return expression, runtime operation or public declaration changes. The
getNodeSystem upstream-before SHA-256 is unchanged; the after SHA-256 and exact
whole-owner text are amended in proofs/targets.json. Both owner texts are now
explicit pins. Uniform LF and CRLF inputs are accepted; mixed endings refuse.
The annotation separately asserts byte-identical transpiled JavaScript with
comments kept and removed. Replay performs zero writes.

The full single-file CommonJSBundle sys.ts census removes only the refusal at
1610:22 (phase refusal_scan), with zero new or changed findings. The annotated
return's `module: any` produces no new finding: computed-path require calls are
already modeled as never by the existing host model. This amendment adds no
exception or host axiom. require-result-mutant.cjs restores the exact original
arrow, and proofs/require-result-contract.cjs checks pins, drift, duplicates,
half-adapted input, mixed endings and replay. Full evidence and acceptance
receipts belong on `typescript/require-result-1610-evidence`, under
`go/progress/census/require-result-1610/`. Nothing is submitted to Loom.

The existing proofs/check.cjs source-scope oracle also undoes the annotation.
Its source inventory is rebased from the historical 746 files to this task's
main 8e3a784aa inventory of 747 files; the before/after inventories must still
match exactly. Its two crypto JavaScript scope checks remain unchanged and pass.

## Fresh resolution host amendment (#b8ffarm)

JavaScript-changing and value-identical under the audited zero-write and
no-function-observer conditions. The require call now constructs a fresh
ModuleResolutionHost projection whose exact-parameter arrows call nodeSystem
as receiver. Optional members are conditionally initialized; absent members remain
absent. This amends the same whole-owner after pin after ad8ca5a3's require
result annotation. See PROOF-resolve-host.md,
proofs/resolve-host-contract.cjs, proofs/resolve-host-fixture.cjs and
resolve-host-mutant.cjs. The path counters for getDirectories, trace and
getCurrentDirectory are zero; separate direct checks cover those explicitly
authorized exceptions. The lane never exercises this require path.

## watchDirectory boundary forwarder (#cyjqp5f)

JavaScript-changing and value-identical under the 13-site recursive read audit.
The exact-parameter System.watchDirectory forwarder normalizes the optional
recursive argument with `!!recursive` at the getNodeSystem boundary. The inner
createSystemWatchFunctions boolean contract and every downstream signature stay
unchanged. This amends the same whole-owner after text and SHA-256 after the
require-result and fresh-resolution-host amendments; earlier pins are unchanged.
No rest, default, assertion, host axiom, or census exception is introduced.

See PROOF-watch-directory.md, proofs/watch-directory-contract.cjs,
proofs/watch-directory-witness.cjs and watch-directory-mutant.cjs. Summaries and
receipts are on typescript/watch-directory-1533-evidence; raw evidence remains
in scratch with SHA-256 and byte sizes recorded in the report. No Loom submission.

## Write-file construction amendment

See ../99-correctness-write-file-construct/README.md and PROOF.md.
The owner pins are regenerated by this directory's `adapt.cjs --pin TREE`;
normal application retains whole-owner guards and composes the parent edits.

Fresh acceptance: construction proof;
evidence [`6b362fe55551e862c3d8775047e0e2dc41317a45`](https://github.com/system-inc/adamic/tree/6b362fe55551e862c3d8775047e0e2dc41317a45/stage3/census/write-file-slot-scout/construct-1).

## Dynamic watch interval amendment (#cyjqp5f)

On ceadba1d (#8581h73), the internal watch-file path admits number | undefined. The public factory result takes pollingInterval?: number; only the dynamic priority poller validates membership in PollingInterval and otherwise calls Debug.fail naming the interval. Other modes retain arbitrary numeric intervals such as symlinkWatching's 10. System and watchDirectory are unchanged. This directory's owned portion is amended in its exact after pin and digest; downstream getNodeSystem pins carry the widened Node worker. The guard is JavaScript-changing; the remaining interval edits erase. Full census, count, fixture/mutant, contracts, stock/Adamic checks, per-file JavaScript, declarations and unfiltered lane receipts are on typescript/watch-functions-1532-evidence under watch-functions-1532-evidence/cead-check-1532/.

## Recordreplay amendment, task #b7phwab

The adapter removes `as any` and its parentheses from getNodeSystem's
nodeSystem.debugMode read of `process.recordreplay`. It restores exactly
ff0e5859's `src/recordreplay.d.ts` bytes and the erased
`import type {} from "../recordreplay.js";` in the reserved import line.
The AST lookup and all composed adapter-99 edits from 163bdeaf remain intact.
The declaration and import are outside getNodeSystem and the pinned node:
import block, so restoring them does not change an owner pin.

The file is required for **stock tsc's build of the adapted tree**:
go/progress/adapted_tree's TestProduct_Stage3AdaptedTree runs hereby local with
@types/node. Adamic's Node-prelude augmentation is visible only to Adamic's
loader; that stock build never sees it. The file was dropped because the two
environments were confused, and is restored because hereby local reports
TS2339 without it. The declaration adds no runtime value; its import erases.

`proofs/recordreplay/check.py SCRATCH` checks exact source scope, canonical
file bytes and no-write replay, then runs the actual Adamic loader and a
separate unmodified stock TypeScript program with @types/node. The stock
program loads the real file through the real import: it injects no Node
augmentation or virtual declaration, and masking only that file must give
TS2339 for recordreplay. `ADAMIC_BIN` names the production CLI for the loader
check. `proofs/recordreplay-contract.cjs` retains AST relocation, wrong-store,
wrong-property, duplicate-read and shadow rejection controls.

The acceptance build is TestProduct_Stage3AdaptedTree itself, including hereby
local and hereby tests. Its negative control removes the declaration after
apply and before hereby local, so the same product test must fail with TS2339.
Historical amendment-5 evidence used an injected stock prelude and did not
prove this build; it is not the acceptance proof for this restoration.

## Load test and plant

`test.cjs` loads both compilers, stock TypeScript 6.0.3's and the adapted tree's built one, each in a Node of its
own, with node:crypto present and made absent (#a63qc3y). Present, both hash as Node's SHA-256. Absent, stock falls
back to djb2 and the adapted compiler stops at its load, the change this adapter makes. go/progress/adapted_tree's
TestWasmCryptoImportLoadsBothCompilers builds the adapted tree's product and runs it:

```sh
go test -count=1 -timeout 0 -run '^TestWasmCryptoImportLoadsBothCompilers$' ./go/progress/adapted_tree/
```

`test.mutants.md` holds its plant, a createHash store of generateDjb2Hash.
