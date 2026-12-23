#!/usr/bin/env bash
# Intended for morning/evening cron. Every invocation measures a fresh adapted tree.
set -euo pipefail
SECONDS=0
# STAGE3_METER_OPEN_TASKS is handed in by the daily ask and inherited by report.py.
# Check it before an expensive measurement; no task-store access happens here.
if [[ ${STAGE3_METER_OPEN_TASKS+x} ]]; then
    [[ -r $STAGE3_METER_OPEN_TASKS && -f $STAGE3_METER_OPEN_TASKS ]] || { echo "unreadable STAGE3_METER_OPEN_TASKS: $STAGE3_METER_OPEN_TASKS" >&2; exit 2; }
    STAGE3_METER_OPEN_TASKS="$(cd "$(dirname "$STAGE3_METER_OPEN_TASKS")" && pwd)/$(basename "$STAGE3_METER_OPEN_TASKS")"
    export STAGE3_METER_OPEN_TASKS
fi
repository=$(cd "$(dirname "$0")/../../.." && pwd)
cd "$repository"
# shellcheck disable=SC1091
. "$repository/go/setup/cohere-typescript-path.sh"
for prerequisite in adamic/language/apply.sh go/progress/census/tool/main.go go/progress/census/latent/make_overlay.py; do
    [[ -f $prerequisite ]] || { echo "missing prerequisite: $prerequisite (merge stage3-base/tsc-census)" >&2; exit 1; }
done
compiler_mode=${STAGE3_METER_COMPILER:-single}
case $compiler_mode in
    single | per-ref) ;;
    *) echo "invalid STAGE3_METER_COMPILER: $compiler_mode (expected single or per-ref)" >&2; exit 2 ;;
esac
latent_mode=${STAGE3_METER_LATENT:-full}
case $latent_mode in
    full) latent_full=1 ;;
    first-error) latent_full=0 ;;
    *) echo "invalid STAGE3_METER_LATENT: $latent_mode (expected full or first-error)" >&2; exit 2 ;;
esac
# Resolve every source pin before creating any artifacts. The area label is a
# compatibility alias for main; the retired area branch is never fetched.
git fetch origin +main:refs/remotes/origin/main >&2
main_ref=${STAGE3_METER_MAIN_REF:-origin/main}
main_commit=$(git rev-parse --verify "${main_ref}^{commit}") || { echo "cannot pin main: $main_ref" >&2; exit 1; }
area_ref=${STAGE3_METER_AREA_REF:-$main_commit}
area_commit=$(git rev-parse --verify "${area_ref}^{commit}") || { echo "cannot pin area alias: $area_ref" >&2; exit 1; }
[[ $main_commit == "$area_commit" ]] || { echo "main and area alias resolve to different shas" >&2; exit 1; }
git cat-file -e "$main_commit^{tree}" || exit 1
runs=${STAGE3_METER_RUNS:-$repository/go/progress/meter/runs}
mkdir -p "$runs"
stamp=$(date -u +%Y%m%dT%H%M%SZ)
run=$(mktemp -d "$runs/$stamp.XXXXXX")
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stage3-meter.XXXXXX")
printf 'run: %s\n' "$run"
# Capture this box before building or preparing either measured tree.
python3 "$repository/go/progress/meter/box.py" "$run/box.json" start

# apply deliberately requires an explicit upstream input on a cold cache.
# Bootstrap the exact recorded tag when the scheduler has not supplied one.
if [[ -z ${ADAMIC_TYPESCRIPT_SOURCE:-} && -f $repository/adamic/language/source.json ]]; then
    upstream_url=$(git show "$main_commit:adamic/language/source.json" | python3 -c 'import json; print(json.load(__import__("sys").stdin)["repository"])')
    upstream_tag=$(git show "$main_commit:adamic/language/source.json" | python3 -c 'import json; print(json.load(__import__("sys").stdin)["tag"])')
    git clone --depth 1 --branch "$upstream_tag" "$upstream_url" "$scratch/upstream" > "$run/upstream.log" 2>&1
    export ADAMIC_TYPESCRIPT_SOURCE=$scratch/upstream
fi
checkout_commit=$(git rev-parse HEAD)
python3 - "$run/compiler-mode.json" "$compiler_mode" "$checkout_commit" "$main_commit" "$area_commit" "$latent_mode" <<'PYTHON'
import json, sys
path, mode, checkout, main, area, latent_mode = sys.argv[1:]
with open(path, 'w') as output:
    json.dump({'mode': mode, 'latent_mode': latent_mode, 'measurement_sources': {'main': 'main', 'area': 'main'}, 'commits': {'main': main if mode == 'per-ref' else checkout,
                                      'area': area if mode == 'per-ref' else checkout}}, output, indent=2)
    output.write('\n')
PYTHON
build_census() {
    local source=$1 destination=$2 logs=$3
    mkdir -p "$destination"
    (cd "$source" && go build -o "$destination/census" ./go/progress/census/tool) > "$logs/build.log" 2>&1
    python3 "$repository/go/progress/census/latent/make_overlay.py" "$source" "$destination/latent-overlay" > "$logs/latent-overlay.log" 2>&1
    gofmt -w "$destination/latent-overlay/"*.go
    python3 "$repository/go/progress/meter/entry_overlay.py" "$destination/latent-overlay" "$destination/entry-overlay" > "$logs/entry-overlay.log" 2>&1
    gofmt -w "$destination/entry-overlay/"*.go
    (cd "$source" && go build -buildvcs=false -overlay="$destination/entry-overlay/overlay.json" -o "$destination/entry-census" ./go/progress/census/latent/tool) > "$logs/entry-build.log" 2>&1
    (cd "$source" && go build -buildvcs=false -overlay="$destination/latent-overlay/overlay.json" -o "$destination/latent-census" ./go/progress/census/latent/tool) > "$logs/latent-build.log" 2>&1
}
if [[ $compiler_mode == single ]]; then
    build_census "$repository" "$scratch" "$run"
fi
for label in main; do
    commit=$main_commit
    [[ $label == main ]] || commit=$area_commit
    mkdir -p "$scratch/$label-source" "$run/$label"
    # The adaptations sit at adamic/language from the layout move (#bbx919d) and at stage3 before it.
    adaptations=adamic/language
    git cat-file -e "$commit:$adaptations" 2> /dev/null || adaptations=stage3
    # Each ref supplies its own apply script and adaptations. Its generated
    # patch-set stays in this snapshot instead of modifying the working tree.
    binaries=$scratch
    if [[ $compiler_mode == per-ref ]]; then
        # Detached worktrees retain each compiler's exact sources and submodule pins.
        git worktree add --detach "$scratch/$label-source" "$commit" > "$run/$label/checkout.log" 2>&1
        # The local TypeScript clone is wherever this checkout's libraries/cohere/.gitmodules puts it, read by the one
        # reader go/setup/ shares, so the insteadOf still names a repository once cohere moves the submodule.
        cohere_typescript=$(cohere_typescript_path "$repository") || { echo "cannot read cohere's TypeScript submodule path from $repository/libraries/cohere/.gitmodules" >&2; exit 1; }
        if ! git -C "$scratch/$label-source" -c protocol.file.allow=always \
            -c "url.file://$repository/libraries/cohere.insteadOf=https://github.com/system-inc/cohere.git" \
            -c "url.file://$repository/libraries/cohere/$cohere_typescript.insteadOf=https://github.com/system-inc/TypeScript.git" \
            submodule update --init --recursive --depth 1 > "$run/$label/submodules.log" 2>&1; then
            # A later main may pin dependencies absent from this worker's cache.
            # Retry their recorded origins; Git still checks out each exact gitlink.
            git -C "$scratch/$label-source" submodule sync --recursive >> "$run/$label/submodules.log" 2>&1
            git -C "$scratch/$label-source" -c protocol.file.allow=always submodule update --init --recursive --depth 1 >> "$run/$label/submodules.log" 2>&1
        fi
        binaries=$scratch/$label-binaries
        build_census "$scratch/$label-source" "$binaries" "$run/$label"
        git -C "$scratch/$label-source" submodule status --recursive > "$run/$label/submodule-pins.txt"
        git -C "$scratch/$label-source" status --porcelain --untracked-files=no > "$run/$label/compiler-status.txt"
        [[ ! -s $run/$label/compiler-status.txt ]] || { echo "dirty pinned compiler: $label" >&2; exit 1; }
        sha256sum "$binaries/census" "$binaries/latent-census" "$binaries/entry-census" > "$run/$label/binaries.sha256"
    else
        git archive "$commit" "$adaptations" > "$scratch/$label.tar"
        tar -xf "$scratch/$label.tar" -C "$scratch/$label-source"
    fi
    # Cold daily checkouts need the apply tool's lockfile-pinned packages.
    if [[ -f $scratch/$label-source/$adaptations/api/package-lock.json ]]; then
        (cd "$scratch/$label-source/$adaptations/api" && npm ci --ignore-scripts --no-audit --no-fund) > "$run/$label/packages.log" 2>&1
    fi
    bash "$scratch/$label-source/$adaptations/apply.sh" "$scratch/$label-adapted" > "$run/$label/apply.log" 2>&1
    entry=$scratch/$label-adapted/src/tsc/tsc.ts
    [[ -f $entry ]] || { echo "missing tsc entry: $entry" >&2; exit 1; }
    mkdir -p "$run/$label/tsc"
    # Only main is measured; area is a compatibility label for these same records.
    "$binaries/census" "$entry" "$run/$label/tsc/census.jsonl" > "$run/$label/tsc/census.log" 2>&1
    # Both latent passes run the scoped post-lowering tail on each unit's snapshot (LATENT_TAIL, #hcxsh1k): body
    # findings stay byte-identical, and tail stops are counted on their own line, never in the body totals.
    # The entry pass is timed by unit too, so a slow day names its units (#20pb346: Nov 6 ran 1 h 41 m and the run held
    # no per-unit time for it).
    LATENT_TIMES="$run/$label/tsc/latent-times.jsonl" LATENT_FULL=$latent_full LATENT_ASSERT_NO_OUTPUT=1 LATENT_TAIL=1 "$binaries/entry-census" "$entry" "$run/$label/tsc/latent.jsonl" > "$run/$label/tsc/latent.log" 2>&1
    "$binaries/census" "$scratch/$label-adapted/src/compiler" "$run/$label/census.jsonl" > "$run/$label/census.log" 2>&1
    LATENT_TIMES="$run/$label/latent-times.jsonl" LATENT_FULL=$latent_full LATENT_ASSERT_NO_OUTPUT=1 LATENT_TAIL=1 "$binaries/latent-census" "$scratch/$label-adapted/src/compiler" "$run/$label/latent.jsonl" > "$run/$label/latent.log" 2>&1
done
# Copy all raw streams and preparation logs before reporting and gzip. Paths in
# the copied streams still name main-adapted, so both labels use that tree.
cp -a "$run/main" "$run/area"
python3 "$repository/go/progress/meter/box.py" "$run/box.json" end
# Snapshot exactly the pinned, tracked reports, excluding uncommitted scratch runs.
mkdir -p "$scratch/committed/go/progress/meter/runs"
if git cat-file -e "$main_commit:go/progress/meter/runs" 2>/dev/null; then
    git archive "$main_commit" go/progress/meter/runs > "$scratch/committed-runs.tar"
    tar -xf "$scratch/committed-runs.tar" -C "$scratch/committed"
fi
STAGE3_METER_COMMIT="$checkout_commit" python3 go/progress/meter/report.py "$scratch/main-adapted" "$scratch/main-adapted" "$run" "$stamp" "$main_commit" "$area_commit" "$scratch/committed/go/progress/meter/runs"
gzip "$run/main/latent-times.jsonl" "$run/area/latent-times.jsonl" "$run/main/tsc/latent-times.jsonl" "$run/area/tsc/latent-times.jsonl" "$run/main/tsc/census.jsonl" "$run/area/tsc/census.jsonl" "$run/main/tsc/latent.jsonl" "$run/area/tsc/latent.jsonl" "$run/main/census.jsonl" "$run/area/census.jsonl" "$run/main/latent.jsonl" "$run/area/latent.jsonl"
python3 - "$run" "$SECONDS" <<'PYTHON'
import json, pathlib, sys
run = pathlib.Path(sys.argv[1])
seconds = int(sys.argv[2])
(run / 'timing.json').write_text(json.dumps({'elapsed_seconds': seconds}) + '\n')
with (run / 'README.md').open('a') as output:
    output.write("\nArea reuses main's measurement, not a second measurement. main/ was copied to area/ before reporting and gzip; both labels use main-adapted. See compiler-mode.json measurement_sources.\n")
    output.write(f'\nElapsed: {seconds // 60}m {seconds % 60}s.\n')
PYTHON
cat "$run/report.md"
# A scoped pass that panicked measured nothing past itself, so the day is a run that broke (exit 1), never a clean count
# (#s21g570).
python3 - "$run/report.json" <<'PYTHON'
import json, sys
main = json.load(open(sys.argv[1]))['trees']['main']
broke = False
for name, summary in (('per-file pass', main['latent_lowering']), ('tsc entry pass', main['tsc_entry']['lowering_census'])):
    # An entry the checker rejected has no lowering census, and so no tail.
    panics = summary['scoped_tail_panics'] if summary else {}
    if panics:
        by_pass = ', '.join(f'{each} on {count} units' for each, count in panics.items())
        print(f'scoped tail panicked in the {name}: {by_pass}, so no pass after it was measured there', file=sys.stderr)
        broke = True
sys.exit(1 if broke else 0)
PYTHON
# The day's record is whole; only its exit carries the tsc entry pass's relation budget (#ny0c3gb). It exits 3,
# its own code, so go/progress/meter_daily/run.sh can tell a day over budget from a run that broke.
python3 - "$run/report.json" <<'PYTHON'
import json, sys
budget = json.load(open(sys.argv[1])).get('relation_budget') or {'status': 'missing', 'why': 'no verdict in report.json'}
if budget['status'] != 'ok':
    print(f"relation budget {budget['status']}: assignable {budget.get('assignable')} of {budget.get('threshold')} pairs; {budget['why']}", file=sys.stderr)
    sys.exit(3)
PYTHON
