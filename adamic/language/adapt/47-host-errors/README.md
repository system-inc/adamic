# Host errors and bounded byte reads

Some records this page links were removed Dec 3 as dead evidence; they are in git history at adamic/language/adapt/47-host-errors/evidence/.

Records this page linked were removed from the tree on Dec 7 and Dec 9 and are kept in git history before those dates.

Adaptation 47 adds `src/compiler/hostErrors.ts` to the external TypeScript
6.0.3 tree, rewrites two caught-property reads, and adds seven BOM assertions
in sys.ts. Four caught-property sites are deliberately declined. No checker
option is relaxed. The full-series default oracle has one pre-existing API
failure, so this unit does **not** claim the requested empty baseline diff.

Input: microsoft/TypeScript v6.0.3, commit
`050880ce59e30b356b686bd3144efe24f875ebc8`. Adamic base:
`origin/area/stage3` at `a62e1f9de6c91080ddabfa375479fb437a46ed0c`, which
already contains current main `f8013f0`. The requested branch was created
from current main and the area branch merged by fast-forward. No rebase,
force-push, main push, or PR is used. Only this directory is delivered.
The generated shared scoreboard was saved here and restored in the repository.

## Helpers and source edits

Both functions are plain TypeScript with explicit narrowing, no cast, no any,
and no non-null assertion:

```ts
/** @internal */
export function errorCode(error: unknown): string | undefined {
    return typeof error === 'object' && error !== null && 'code' in error && typeof error.code === 'string'
        ? error.code
        : undefined;
}

/** @internal */
export function errorMessage(error: unknown): string | undefined {
    return typeof error === 'object' && error !== null && 'message' in error && typeof error.message === 'string'
        ? error.message
        : undefined;
}
```

The fs worker's required errorCode signature is unchanged. The new .ts file
exists only in the external tsc checkout; the Adamic repository contains .cjs
tooling and evidence, no committed tsc checkout or new .ts program.
The compiler's existing `**/*` includes the helper. Neither helper is added to
the public namespace barrel; both are marked internal.

adapt.cjs uses stock 6.0.3's parser and checker, identifies caught receivers by
symbol identity and unknown type, and imports directly from `./hostErrors.js`.
It edits current parsed spans, preserves existing CRLF source bytes, validates
all planned edits before writing, and rejects helper-content or reviewed-site
drift. It validates the fixed mkdir and builtin-require producers, byte-buffer
producer, guard expressions, pair-loop bounds, and counts. It never applies a
regular expression to source. Earlier assertions are recognized rather than
reinserted. There are no subdirectory catch-property reads to rewrite.

Incremental scoreboard: **3 files, 16 lines added, 5 removed**. The seven new
byte assertions occupy three existing condition lines. Two byte-swap reads
already have assertions from adaptation 32 and are retained.

## Catch census and behavior proof

The AST census finds **26 actual catch clauses: eight with bindings and 18
without bindings**. Comments and generated-helper template strings are not
compiler catch clauses. Six bound clauses read caught properties. The other
two already accept unknown without property access. All 18 bindingless catches
remain unchanged. evidence/stock-after.json records every clause.
Locations below use the pre-47 adapted tree, not edit addresses.

| Site                                       | Action                                | Producer and behavior                                                                                                                                                                                                                                                                                                                                                                                                  |
| ------------------------------------------ | ------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| sys.ts:1553, createDirectory               | `e.code` becomes `errorCode(e)`       | The try contains only `_fs.mkdirSync(directoryName)`. Ordinary Node validates the path and calls its native mkdir binding; filesystem and validation errors are Error objects with string codes. EEXIST remains swallowed; other errors are rethrown by identity. Fixture 13 observes existing directory, existing file/EEXIST, and missing parent/ENOENT.                                                             |
| tracing.ts:66, startTracing                | `e.message` becomes `errorMessage(e)` | The try contains only fixed builtin `require("fs")`. The normal Node builtin loader loads fs without running a user module. Its loader failures are Error objects with string messages. The existing `\|\| e` fallback remains, including empty messages. The fixed fs builtin is present on the measured Node. Six extracted catch-body cases compare name/message, including empty messages and ordinary primitives. |
| sys.ts:1280, watchPresentFileSystemEntry   | decline                               | createSystemWatchFunctions takes fsWatchWorker and getModifiedTime from its caller; the try also calls the returned watcher's on method. The type contracts impose no thrown-value constraint. An injected worker throwing null makes the original code throw TypeError; unconditional errorCode would instead select polling. An extracted actual function demonstrates this.                                         |
| program.ts:406, createGetSourceFile        | decline                               | readFile is a supplied callback, and performance hooks also execute inside the try. A callback can throw null/undefined or an object with a numeric message. Original null/undefined reads throw TypeError; original numeric messages reach onError unchanged. A string-only helper would change each outcome.                                                                                                         |
| program.ts:441, createWriteFileMeasuringIO | decline                               | actualWriteFile, createDirectory and directoryExists are supplied callbacks, reached through writeFileEnsuringDirectories. The same null/undefined and numeric-message counterexamples apply and are executed against the extracted original function.                                                                                                                                                                 |
| commandLineParser.ts:2301, tryReadFile     | decline                               | Public config-file readers accept a supplied readFile callback. Numeric messages are passed to diagnostic construction; null/undefined makes the original property read throw. All three cases are executed against the actual extracted function.                                                                                                                                                                     |
| program.ts:2847, runWithCancellationToken  | unchanged                             | instanceof OperationCanceledException narrows before use; the original value is rethrown. No TS18046.                                                                                                                                                                                                                                                                                                                  |
| sys.ts:1621, nodeSystem.require            | unchanged                             | The caught unknown is returned as the error value, without reading properties. No TS18046.                                                                                                                                                                                                                                                                                                                             |

The two accepted proofs concern **unmodified Node builtins**, consistent with
the native host's stated Node-shaped error contract. They do not certify
monkeypatched fs functions, CommonJS loader hooks, proxies, or user getters.
Such alterations can throw arbitrary values even from the fixed builtin sites.
This limitation is explicit; the compiler's actual injected-host interfaces
above are declined rather than assigned that stronger contract.

For ordinary non-null primitives, a JavaScript property read usually produces
undefined and the helpers also return undefined. A primitive's prototype can
supply properties; a function can carry properties; and a non-string field can
be present on an object. The helpers filter all these cases. Null and undefined
are more significant: the original read throws while the helpers return
undefined. Stable inherited string fields on objects are retained by `in`.
Getter/proxy side effects need a separate proof because the helpers check and
then reread a field. Node's ordinary error fields are stable data properties.
No claim is made that a helper is a universal replacement for property access.

## Byte-order marks

All nine buffer reads are required values; two writes are left alone.
The Node readFileSync result is a dense Buffer, not a sparse caller array.
There is no callback or resizing between the guard and the reads.

| Reads                                 | Presence proof                                                                                       | Change in 47                     |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------- | -------------------------------- |
| BE buffer[0], buffer[1]               | `len >= 2`, len initialized from buffer.length                                                       | two assertions                   |
| Swap buffer[i], buffer[i + 1]         | `len &= ~1`; i starts at zero, advances by two, and i < even len proves i + 1 < len <= buffer.length | existing two assertions retained |
| LE buffer[0], buffer[1]               | `len >= 2`                                                                                           | two assertions                   |
| UTF-8 buffer[0], buffer[1], buffer[2] | `len >= 3`                                                                                           | three assertions                 |

This follows adaptation 30's checked-read pattern. Each read stays at its
original evaluation point. Stock TypeScript emits the readFile function
**byte-identically** before and after. Fixtures 01-04 receive the actual
adapted readFile function, covering UTF-8, UTF-8 BOM, UTF-16LE/BE, malformed
input, short and odd tails, missing files and directory failures.

## Measured checks

Stock census uses the compiler project and Node declarations, with Adamic's
strict options and ESNext/Bundler module settings. useUnknownInCatchVariables,
strictBindCallApply, noUncheckedIndexedAccess, exactOptionalPropertyTypes,
noImplicitReturns, noFallthroughCasesInSwitch, verbatimModuleSyntax and
erasableSyntaxOnly are enabled. No config file is edited or option weakened.
The upstream build retains upstream's own configuration; the strict census is
a separate proof, not a claim that upstream enables unknown catches itself.

| Meter                             | Before | After | Buffer mutant |
| --------------------------------- | -----: | ----: | ------------: |
| Stock TS18046                     |      6 |     4 |             4 |
| Unasserted buffer reads           |      7 |     0 |             1 |
| Stock diagnostics within readFile |      0 |     0 |     1, TS2322 |
| All compiler stock diagnostics    |    733 |   731 |           732 |

The four stock TS18046 remainders are exactly the declined sites above.
BOM equality expressions themselves are accepted by stock TypeScript even
without assertions; the independent census presence check covers those too.
This is not a claim that all 731 general checker diagnostics were repaired.
The shared real Adamic census is recorded separately in evidence/adamic.json.
Its whole-program TS18046 count is **8 -> 6**: the same four declined catch
reads plus two unchanged non-catch callback reads at transformers/jsx.ts:187.
Those read s.propertyName and s.name in arrayFrom(importSpecifiersMap.values(),
s => ...); the loader infers that callback value as unknown. They are outside
this catch/BOM adaptation. Before checks 78 roots; after checks 79. Every other
whole-program diagnostic-code count is identical. The loader has no Node host
library declarations yet, so the stock census with Node declarations supplies
the independent Buffer type proof.

The helper alone passes the shared loader's checker but reaches **Refused: in**
at hostErrors.ts:3:66. The current lowerer still refuses this reflection
operator. This user-required plain-TypeScript narrowing helper is therefore
ready as a source adaptation, not a claim that it already compiles natively.
No production lowerer or native-host file was edited to bypass the refusal.

verify.cjs checks all **25 host fixtures** against their recorded exact Node
stdout, stderr, and exit codes. It inserts the actual adapted method into
fixture 13 and the actual adapted readFile into 01-04. The remaining 20 fixtures
serve as unchanged host controls. This is Node proof, not native host execution.
It also checks primitive/field helper contracts, six tracing catch cases,
all four declined-site counterexamples, absence of casts/any/! in the helper,
readFile JavaScript equality, and byte-identical idempotence. A real second
adapter CLI run reports zero edits. Fresh apply.sh discovery matches all three
changed-file SHA-256 values from the separately adapted tree.

Mutants actually run:

- The helper validates/returns message instead of code. The adapted fixture 13
  rethrows EEXIST instead of swallowing it; its exact Node observation differs.
  verify.cjs catches this at runtime, not by a compiler rejection.
- One byte-pair RHS `buffer[i + 1]!` loses its assertion in a separate scratch
  tree. census.cjs --check exits 1: one unasserted read and TS2322 at the buffer
  assignment, number | undefined not assignable to number. The original adapted
  tree remains intact. This assertion existed before 47 but belongs to the
  requested readFile buffer proof; the same census also covers the seven new
  BOM assertions. Earlier intermediate runs without the complete module/type
  setup only caught the presence violation; the final report includes TS2322.

## Public API and default oracle

api.cjs verifies pristine emission against upstream's pristine API reference,
reconstructs adaptation 20's **189 allowed changed lines** from its parsed,
validated optional-declaration owner ledger, and compares pre/post-47 public
API bytes. The SHA-256 values match; there is no errorCode/errorMessage function
or hostErrors module in the public snapshot. The helper's separate internal
module declaration is not a public namespace export.

The starting full-series pipeline also changes **28 public API lines beyond
that allowance**, from adaptation 40: 27 brand-field lines and ErrorCallback's
arg0 type. Its adapter changes the reference snapshot to match these, so a
naive full-series run would conceal them. This unit reconstructs the reference
with only the authorized 189 optional-property changes, exposing the other 28.
No such reference change is committed to Adamic. api-proof.json lists each
pre-existing difference. They exist before adaptation 47 and remain identical
after it. Fixing adaptation 40 is outside this unit's territory.

The **default all-runner oracle actually ran**, unfiltered, four workers:
**106,366 passing, 1 failing, 0 pending**. Install/build exited 0; tests exited 1.
Only `api/typescript.d.ts` differs, by those 28 pre-existing lines. There are no
other baseline differences. Install 2.294s, build 13.005s, tests 359.803s,
wall 375.172s. The baseline.diff artifact is deliberately nonempty. This is
an observed failure, not an empty-diff pass with an enlarged exception.

Setup passed: Go 0s, clang 1s, Node 1s, submodules 1s, cache warm 121s,
total 121s; nproc 5, cgroup quota 4, Node 24.19.0, Go 1.27.1, clang 20.1.8.
The printed environment is /workspace/adamic-tools/env.sh. All test output
went to logs. The full Adamic gate, native tsc, lint, browser integrations,
Windows execution and alternate Node versions were not run.

## Reproduction

Run from the Adamic repository with the setup environment sourced and stock
6.0.3 available on NODE_PATH (apply.sh installs it under its cache). Use fresh
output paths. The optional-owner ledger in evidence came from adaptation 20's
JSON stdout in the before apply log. The pristine checkout must also be built
with upstream's npm ci and npm run build before the API check.

```sh
bash go/setup/setup.sh > /tmp/host-errors-setup.log 2>&1
source /workspace/adamic-tools/env.sh
unit=adamic/language/adapt/47-host-errors
adamic/language/apply.sh /tmp/tsc-47 > /tmp/tsc-47-apply.log 2>&1
node "$unit/census.cjs" /tmp/tsc-47 /tmp/tsc-47-census.json --check > /tmp/tsc-47-census.log 2>&1
node "$unit/verify.cjs" /tmp/pre-47 /tmp/tsc-47 /tmp/tsc-47-proof.json > /tmp/tsc-47-proof.log 2>&1
node "$unit/adapt.cjs" /tmp/tsc-47 > /tmp/tsc-47-idempotence.log 2>&1
node "$unit/api.cjs" /tmp/pristine /tmp/pre-47 /tmp/tsc-47 "$unit/evidence/optional-owners.json" /tmp/tsc-47-api.json --prepare-oracle > /tmp/tsc-47-api.log 2>&1
go/progress/oracle/run.sh /tmp/tsc-47 /tmp/tsc-47-oracle > /tmp/tsc-47-oracle.log 2>&1
go build -o /tmp/tsc-47-census ./go/progress/census/tool > /tmp/tsc-47-census-build.log 2>&1
/tmp/tsc-47-census /tmp/tsc-47/src/compiler /tmp/tsc-47-adamic.jsonl > /tmp/tsc-47-adamic.log 2>&1
node "$unit/mutate-buffer.cjs" /tmp/tsc-47-mutant-copy > /tmp/tsc-47-mutant-edit.log 2>&1
node "$unit/census.cjs" /tmp/tsc-47-mutant-copy /tmp/tsc-47-mutant.json --check > /tmp/tsc-47-mutant.log 2>&1
```

prepare-oracle must run after the upstream build has produced typescript.d.ts;
api.cjs reads the two existing build artifacts before preparing the reference.
Run another API check without that flag after the oracle rebuild to prove the
final artifact. A pre-47 tree is obtained by applying the series before copying
this directory into a scratch Adamic checkout. Do not delete this directory
from the working repository to obtain it.

Measured scratch paths and logs use /tmp/host-errors-*; the default oracle's
phase logs are /tmp/host-errors-oracle/{install,build,tests}.log. Source stays
outside Adamic. Evidence includes counts, fixture observations, actual mutants,
the API comparison, oracle report/diff, and the incremental scoreboard.

## Metadata and catalog-reset amendment, ff5eddz

The three metadata records in startTracing read meta's fields explicitly. The
meta local and its single timestamp() call remain unchanged. The process and
thread records retain name,args,cat,ph,ts,pid,tid key order. The browser record
retains name,cat,ph,ts,pid,tid: its timeline category occupies the position first
introduced by the spread category. Values are unchanged.

The same amendment replaces typeCatalog.length = 0 with typeCatalog.splice(0),
under rulings.md:306-307. The private dense array retains its identity and is
empty after a start. This is labeled JavaScript-changing: splice allocates a
removed-elements array whose return is unused. The existing length write is
currently reported NotYet at 72:9, although the ruling calls it a spec Never.

This amends 47. On current main, 47 checked the fixed builtin loader producer
but did not pin the whole function. meta-spread-pins.json now pins exactly the
incoming function and the completed function, including the existing errorMessage
rewrite the three explicit-read literals, and the splice reset. Only those two whole functions
are accepted, with CRLF/LF normalization. Intermediate catch/literal combinations,
mixed literals, and other function drift refuse before writes. The existing
require("fs") producer check is unchanged; its node:fs amendment is separate.
No other adaptation pins these exact metadata literals.

meta-spread-pin-witness.cjs checks both exact states, no-write replay, and seven
drift controls using 47's own immediate sys, tracing and helper snapshots.
meta-spread-witness.cjs loads both complete built compiler bundles with the
same fixed performance clock, writes and stops real traces in temporary
directories, and compares trace bytes and runtime export keys. It also seeds
the actual private catalog with zero or three entries and checks its state
and identity after a start.
meta-spread-emission.cjs audits every emitted JavaScript file and stops on any
change outside the three literal nodes and the catalog-reset statement. Their small results are included here.

The full census exposes the next stop at 104:46, JSON.stringify object
references, previously hidden by the first spread refusal. The user expressly
accepted this one finding as Compiler's #d9ep7de head 1 boundary, the same
reason already present at 194:67. No other new finding is allowed anywhere in
tracing.ts. PROOF.md quotes the exact findings, records whole-file comparison,
and describes the complete sharded lane count and positive control. Raw logs,
streams, patches and lane observations live on typescript/meta-spread-evidence.

## Qualified fs import amendment, nqp4p7g

Adamic's #00qn5az ruling makes tsc builtin requires top-level node: imports,
following adaptation 93. This JavaScript-changing amendment moves tracing's
fs binding to `import * as fs from "node:fs";`. All 17 remaining uses are
qualified property receivers. The checker verifies their original binding and
then their planned import binding, rejecting collisions, shadowing and bare
namespace values before the sole write. The complete startTracing owner must
match the original, the preceding explicit-metadata finished form, or the new
finished form. Other owner drift still refuses.

The only statement in the loader try was `fs = require("fs");`. Removing it
leaves an empty try, whose catch cannot run. The pinned original rethrow was
`throw new Error(` followed by `tracing requires having fs` and the original
error. The complete empty guard is removed explicitly, rather than retaining
unreachable source text. File operations below that guard remain unchanged.
65 no longer creates tracing's ambient require and retains readonly process.pid.
The now-unused errorMessage import owned by 47 is removed as well.

The final base is the requested fs-view retirement re-cut at 2d7a1683,
including the independent pop/popAll amendment. Raw validation evidence is on
`typescript/tracing-fs-import-evidence`, outside the adaptation inputs.

The amended closed-removal contract distinguishes catch reads from live export
reads: three catch references become zero; the six export-reference expressions
in run.js and typescript.js retain their exact bytes. All 2,256 runtime export
keys, including errorMessage, must match. Only _tsc.js eliminates errorMessage,
whose sole reader there was the removed catch. The hostErrors source body must
contain only imports and function declarations. The emission audit certifies
all other changes as symbol renames or relocation of those declarations.

Node loads node:fs at module evaluation rather than at the first startTracing
call. The builtin load cannot fail on any configuration we run: all are Node
configurations with fs built in. sys.ts already imports node:fs before the CLI
can invoke tracing. A private control-lane counter measures executions of the
old catch, and a forced-failure positive control must fire once. The repeated
trace proof compares two control and two final runs: writeStackEvent's sampled
X events are removed under its 10 ms sampling rule; types, legend, retained
events and plain compilation output are compared independently.
