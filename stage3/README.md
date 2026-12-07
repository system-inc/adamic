# Stage 3 adapted-tree pipeline

Requires Git, Node, npm and Python 3. Upstream source stays outside Adamic.
From the repository root, run these in order:

```sh
stage3/apply.sh /tmp/tsc-adapted > /tmp/tsc-apply.log 2>&1
stage3/oracle/run.sh /tmp/tsc-adapted /tmp/tsc-oracle > /tmp/tsc-oracle.log 2>&1
source /workspace/adamic-tools/env.sh # or the env.sh printed by cloud/setup.sh
go build -o /tmp/tsc-census ./stage3/census/tool > /tmp/tsc-census-build.log 2>&1
/tmp/tsc-census /tmp/tsc-adapted/src/compiler /tmp/tsc-census.jsonl > /tmp/tsc-census.log 2>&1
```

Use a new output path for apply and for each oracle run. Apply refuses an existing
output and builds from the gate inputs' TypeScript checkout, `ADAMIC_TYPESCRIPT_SOURCE`,
whose HEAD must be source.json's commit; it fetches nothing and keeps no clone.
Built products are kept under `adamic-stage3/products` in `ADAMIC_BUILD_CACHE_DIR`, or in
the user cache directory when that is unset (`STAGE3_CACHE` overrides the whole location;
under `ADAMIC_SANDBOX=1` one of the two must be set), as stage3/caches.py decides, the
same way Go's products find the build cache.
It generates upstream diagnostics, runs `adapt/*/adapt.cjs` in numeric order,
and writes `<out>/patch-set.md`, leaving the source checkout unchanged.
To deliberately regenerate the checked-in table, run
`stage3/apply.sh --write-table NEW_OUTPUT_DIRECTORY`; that also writes
`stage3/patch-set.md`. No changes to apply are needed for a new adaptation.
Rows measure successive edits; the total compares final against pristine plus
upstream generation. Setup has zero source changes.

Each later adaptation must be idempotent and use stock typescript@6.0.3's
compiler API, parse current text, and document changed and declined sites.
When later adapters exist, apply exposes stock 6.0.3 through NODE_PATH from
`stage3/api/node_modules`, which the tree provides installed from
api/package-lock.json (a prebuilt tree carries it, a runner links it in). Apply
never runs npm, and refuses an install that isn't that lockfile's, or whose bytes
aren't the ones `api/node_modules.sha256` pins (a lockfile change regenerates it
with `stage3/apply.sh --packages-digest > stage3/api/node_modules.sha256`);
adapters can require("typescript").
An adaptation that edits core.ts's filter, find or every, or utilitiesPublic.ts's
findAncestor, puts their inline predicate arrows back behind lowering's stop until the
body digests in `inferredArrowTscConsumers` (compiler/lower/lowering_predicates_inferred_arrow_slot.go)
are reviewed again against the edited bodies (#etgb12g cause 113).
Record upstream findings in the adaptation's own `LEDGER.md`. See the
[upstream ledger instructions](upstream/README.md) for the required file and
how to generate the combined ledger.
Never weaken Adamic's checker options to improve the census.

The oracle does npm ci, npm run build, and npm test with --light=false,
--workers=4 and --lint=false. It writes phase logs, report.json and baseline.diff;
nonzero exit means failure, including install/build failure or test timeout.
Default tests cover compiler, conformance, project, fourslash, fourslash-server,
transpile and unit tests. Lint, browser integration and ESLint rule tests are
separate tasks. --runners=compiler selects compiler and conformance;
--tests=<regex> narrows a mutant probe. Default test limit is 2400 seconds.
See oracle/REPORT.md for measured runs and throwaway mutants.

Records this page linked were removed from the tree on Dec 7 and are kept in git history before that date.

Run `stage3/lane/run.sh` without arguments for a fresh temporary results
directory, or pass a new results path explicitly. It prints the path first
and the verdict last. The landing lane copies the adapted tree's patch-set.md
beside its report.json,
so each verdict carries the table for the exact tree it tested.
