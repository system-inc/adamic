# Stage 3 landing lane

Run from the checkout that integration intends to land, with Node 24.19.0,
Git, npm and Python 3 available:

```sh
go/progress/lane/run.sh /absolute/path/to/new-results > /absolute/path/to/lane.log 2>&1
```

The results argument is optional. Without it, the lane creates a fresh temporary
directory and prints its absolute path on the first line. With an argument,
the results directory must be new. The verdict remains the last stdout line.
The lane calls this checkout's unmodified
`adamic/language/apply.sh` with `results/adapted-tree`, then its unmodified
`go/progress/oracle/run.sh` with that tree and `results/oracle`. The declaration
guard uses the pinned TypeScript compiler API from the tree's
`adamic/language/api/node_modules`. All command output goes to logs. The lane writes
`execution.json`, `report.json`, a copy of the adapted tree's `patch-set.md`,
and a one-line `verdict.txt`; its own exit is
zero only for PASS. Existing results are never replaced. To replay the guard
against preserved results, run `python3 go/progress/lane/check.py RESULTS`.

`expected.json` deliberately permits exactly one upstream failure:
`unittests:: Public APIs for typescript.d.ts should be acknowledged when they change`.
Both the reporter title and `baseline_diffs == ["api/typescript.d.ts"]` must match.
Apply, install and build must exit zero; upstream tests and oracle must exit
one. All runners, eight workers and no test filter are
required. A timeout,
another single failure, missing evidence, or an unexpected exit fails the lane.
Counts are checked against both oracle JSON and the final reporter summary.
Reporter titles retain their exact words and hierarchy, with the indented
reporter lines joined by one space and the trailing display colon removed.

Platform keys use Node's `process.platform`, `process.arch`, and `process.version`.
Unknown combinations fail before apply. Linux x64 with Node v24.19.0 requires
106,366 passing, one failing and zero pending. The darwin arm64 entry requires
106,369 passing, one failing and zero pending, from @system_adamic's measurement
on area c193801. This worker has measured Linux only. Expectations are checked
in so count changes require an intentional edit.

## Generating the sanction

The manifest is generated from the pinned pristine snapshot, independently of
any full-apply oracle diff, with the stock API dependency the tree provides:

```sh
NODE_PATH="$PWD/adamic/language/api/node_modules" \
  python3 go/progress/lane/generate-api.py "$ADAMIC_TYPESCRIPT_SOURCE" \
  > /tmp/lane-generate.log 2>&1
```

An optional positive integer `line` selects an owner among matching paths and kinds. Generation also reads each `adamic/language/adapt/*/api-sanctions.json` in sorted directory order, validates exact upstream owner types (or whole members with `"replace": "member"`; for a `TypeAliasDeclaration`, the owner type is the whole aliased type), rejects duplicate claims, and hashes these inputs. `"insert": "after"` adds new interfaces or type aliases after a namespace-level declaration.

The argument is the pinned TypeScript checkout. Generation reads pinned
Git objects, rather than trusting modified checkout files. The reconstruction
uses these adaptations' mechanical proof data:

- 20: the 189 optional owner paths in 70's recorded composed API attribution
  (`evidence/wave6/api-attribution.json`), proved by the same parsed-owner
  reconstruction as `20-optional-declarations/check-baselines.cjs`. Add undefined
  to each exact original AST type, retaining the function/conditional parentheses.
- 30: `remaining-api.json` proves only the existing 189/28/1 owners and
  contributes no additional public owner. Its README hands the optional types
  in types.ts to 32 rather than approving a consumer rewrite.
- 32: `handoff-sites.json` and `owner-handoffs/api.json` identify the public
  `AmdDependency.name` and `CommentRange.hasTrailingNewLine` property unions.
  `public-host-sites.json` and `resumed-watch/api.json` additionally prove
  `BuilderProgramHost.createHash`, which was already a property. Match exact
  owner paths, original AST types and before/after proof data. Include only
  existing optional properties whose change is exactly an undefined union;
  preserve function-type parentheses as adaptation 20 does. Original methods
  are excluded even when the host ledger labels them as public owners.
- 33: read every `api-projection.json` under its proof directory. Each records
  zero additional public changes; its AllDecorators and RawSourceMap handoffs
  are internal. A newly recorded public change requires explicit reconstruction.
- 40: `class-rules.json`, with the composed proof's 27 public brands and the
  `ErrorCallback.arg0` payload. Resolve source owners and original any tokens
  before replacing their emitted types, exactly as adaptation 30's composed
  `check-api-baselines.cjs` does. This is 28 distinct API lines.
- 70: its recorded `readonly_owners` proof, exactly `setTextRange.location`.
  Wrap the existing TextRange reference in Readonly, preserving undefined.
- 75: its wave-2 `api.json` public addition. Its own `api-additions.cjs` must
  remove that exact optional property and recover the prerequisite byte for byte.

Generation asserts the 189/0/3/0/28/1/1 counts for 20/30/32/33/40/70/75, unique owner lines and original AST
forms, and records the proof files' SHA-256 hashes. `sanctioned-api.json` includes
the exact generated diff and normalized before/after declarations. The raw
manifest diff is provenance; runtime approval uses normalized declarations.
No API lines are selected from the observed area diff or entered by hand.

## Declaration normalization

First require `oracle/baseline.diff` to exactly describe the reference and local
API files, including its file headers, hunks and context. Extra diff files,
missing lines, or tampered context cannot bypass the declaration guard.

Parse the pristine, reference and local snapshots with stock TypeScript 6.0.3.
Record each namespace/interface header and member under its owner path;
record type aliases and other declarations whole. Number overloads in order.
Each normalized line retains AST kinds, identifiers, literal values, modifiers,
question tokens, signatures, heritage, type arguments and ordered union members.
Ignore source positions, whitespace, quote delimiters and redundant type
parentheses. The leading `|` of a multiline union is only a parser separator;
`a | { ... }["trace"]` and the same union spread over lines normalize equally.
Comment wording is retained as a separate normalized entry, allowing whitespace
reflow but rejecting an extra comment or changed documentation.

Sort the owner keys and compare their original/composed normalized lines exactly
with the generated sanction. An extra owner, missing owner, changed type or
changed declaration kind fails with its owner named. A method-to-property
conversion retains its changed AST kind; formatting normalization does not
approve that structural change.

Some adapters already incorporate proved changes into their reference snapshot;
current apply incorporates 40's 28 changes. Those reference changes must be an
exact subset of the manifest. The complete pristine-to-local composition must
still contain every sanctioned change and no others. This checks the union
without requiring already-accepted reference lines to reappear in the diff.

## Tests and integration boundary

```sh
python3 -m unittest discover -s go/progress/lane -p 'test_*.py' -v > /tmp/lane-tests.log 2>&1
bash -n go/progress/lane/run.sh
```

Tests plant valid API diffs with an unsanctioned member and a missing sanctioned
member, an incorrect passing count, and a different single failure title.
Additional tests verify the three property handoffs and exclusion of method conversions,
and cover changed types, a multiline indexed-access union, accepted
and unproved reference changes, comment additions, source pin, diff tampering,
platform/version mismatch, missing evidence, exits, pending counts and filtered
runs. They execute the same checker CLI on isolated declaration snapshots and
use the real upstream reporter's failure title and count output.

Integration owns wiring the lane into every area/stage3 merge and main push
that touches stage3. This unit changes no adaptation, compiler, shared oracle,
workflow, or fixture bucket. Ordinary `apply.sh` writes its generated table
inside the adapted output tree; only explicit `--write-table` also updates
the checked-in `adamic/language/patch-set.md`. The lane uses ordinary apply and
preserves a copy beside its report.json.
See REPORT.md and evidence for the measured area-tip verdict.

Records this page linked were removed from the tree on Dec 7 and are kept in git history before that date.

## Reading a red lane

report.json now includes failures and cause_counts even when API evidence is
missing. Each failure keeps the full Mocha error, stack top, elapsed time and
timeout limit when captured, and first-40-line previews for each implicated
baseline file. All baseline previews are also available in baseline_previews.
The verdict line appends all five cause counts; the sanctioned API failure
still counts as a baseline-content failure in a passing lane.

failures.md publishes a readable explanation beside verdict.txt. verdict.json
embeds the same details and previews beside the verdict, so the fast gate's
existing report.json and verdict.json publication preserves them without a
workflow change. Cause classification is observational: none of these fields
participates in inspect, api_check, expected counts, or the sanctioned exception.
A metadata collection error is reported separately and never alters status.

See ERRORS_REPORT.md for the real targeted timeout, source-mutation baseline
proof, normal full lane, and dropped-text mutant evidence.

## Thirty-second file-plan measurement

SHARDS_REPORT.md records an input-hashed shared build,
per-file timings, complete candidate test inventory and real input mutants.
The 30-second whole-file constraint is blocked by the upstream
sys/symlinkWatching.ts file: 43.102 seconds cold for 16 passing tests. No valid
sharded gate is claimed; the existing lane command and verdict remain intact.

`python3 go/progress/lane/artifact.py CACHE` prepares and verifies a shared build by
its input hash. This is artifact preparation, not a test unit. The task profiler,
run-tasks.cjs and measure_plan.py are measurement tools. The recorded candidate
plan exits 1 as invalid; it is not a replacement for run.sh. The lane's fixture
suite also verifies artifact invalidation, file ownership, the complete measured
inventory and original IPC observation behavior.

## Gate manifest and case shards

The follow-up [manifest contract](SHARD_CONTRACT.md) supersedes the whole-file
blocker for this lane. `shards.json` uses the exact developer-tools version-1
schema. Its 398 commands share a verified artifact by inputs hash, give each
watcher case an exact upstream `--tests` grep, and keep the same expected counts
and Public APIs sanction. The original run.sh remains available; its optional
`--artifact` mode supplies the same-tree unsharded reference measurement.

CASE_SHARDS_REPORT.md records cold command walls,
complete executed coverage and the real single-watcher failure proof. Developer
tools owns `go/command/steward/policy/run.py stage3()` on `devtools/fast-gate`; it is not
modified here. Artifact preparation precedes test units. The separate
merge_shards.py script checks all actual results against the same-artifact
unsharded lane rather than acting as a parallel unit with undeclared dependencies.

SHARDS_10S_REPORT.md records the current smaller plan,
serial product-path measurements, executed union, CPU-load experiments and mutants.
The older shared-artifact measurement path is reported separately.

## Hashes from the checkout

The old committed artifact key was box-specific: `artifact.input_key()` hashes
stage3 files outside lane/ and go/tests/oracle/node/, plus the box's Node, npm, Git and Python
versions and its platform. Another box cannot be expected to reproduce that key.
The gate product path (`STAGE3_ADAPTED_TREE`) never compared it:
`shard.py:adapted_inputs` returns the product tree after checking the built harness,
API parser digest and runtime, without calling `shared_artifact`.

The committed plan now holds only unit definitions, assignments, expectations,
API digest and runtime. It has no artifact key or unit inputs hashes, and
`shards.json` commands take no `--inputs-hash`. Shared-artifact runners compute the
current artifact key with `artifact.input_key()`. Product units with
`STAGE3_ADAPTED_TREE` use the fixed identity `stage3-adapted-tree` and do not probe
npm or other tool versions: the product and gate planner own their input identity.
Both paths hash `digest(dict(artifact=key, api=plan['api_digest'], runtime=runtime_hash(), unit=unit))`.
Reports retain both computed values. A handed shared artifact must still have
exactly this checkout's key and inputs, successful producer phases, and verified
payload and API bytes. Merge computes the current key and unit hashes itself.
Loom and Operations declare reads of adaptation inputs, pinned TypeScript and
adamic/language/api to rerun units when those inputs change; no go/setup/ or loom changes
are part of this change.

Prepare a shared artifact outside test units, then measure its commands:

```sh
python3 -B go/progress/lane/prepare_shards.py /absolute/cache > /absolute/prepare.log 2>&1
STAGE3_ARTIFACT=/absolute/cache/KEY \
  python3 -B go/progress/lane/measure_shards.py /absolute/new-results --concurrency 1 \
  > /absolute/shards.log 2>&1
```

For the gate product path, set `STAGE3_ADAPTED_TREE=/absolute/product/tree`
instead. Use the gate-built product, which omits node_modules; the runner links
the pinned adamic/language/typescript install into each private view.

Regenerate the plan with `python3 -B go/progress/lane/shard_plan.py /absolute/cache/KEY`
and the Go declarations with `python3 -B go/progress/lane/generate_shards.py`.
Adaptation edits alone leave all three generated files byte-identical.
`prove_hash_mutants.py` runs the three retained hash mutants against named tests
without modifying production files. See HASH_FROM_TREE_REPORT.md for validation.
