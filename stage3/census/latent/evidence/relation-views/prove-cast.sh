#!/usr/bin/env bash
# Run from the cast-pin checkout with its pinned submodules initialized.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
base=8ba0d981c865e627b08780db05ee9bc79934bc02
test=TestLatentOptionalCastTakesScannedRelationView
reason='a cast from Type to TypeParameter whose only failure is an optional field the source lacks, which no relation view checks: constraint'
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

# The two refs share the production compiler. Keep the head's overlay
# machinery and test, and substitute only main's exact first-error driver.
git diff --exit-code "$base" HEAD -- internal/lower cohere
python3 stage3/census/latent/make_overlay.py "$PWD" "$scratch"
python3 - "$PWD" "$scratch/overlay.json" "$base" <<'PY'
import json
from pathlib import Path
import subprocess
import sys

root, manifest, base = sys.argv[1:]
config = json.loads(Path(manifest).read_text())
hook = Path(config["Replace"][f"{root}/internal/lower/latent_hook.go"])
source = hook.read_text()
main = subprocess.check_output(
    ["git", "show", f"{base}:stage3/census/latent/lower.go.txt"], text=True
)
entry = "func latentRun("
end = "// Directory censuses use the union"
driver = main[main.index(entry):main.index(end)].replace(entry, "func latentRunMain(", 1)
start = source.index("{", source.index(entry)) + 1
source = source[:start] + '''
    if os.Getenv("CENSUS_CAST_PROOF") == "main" {
        latentRunMain(ctx, program, emit)
        return
    }
''' + source[start:]
install = "l.relationViews = maps.Clone(relationViews)"
assert source.count(install) == 1
source = source.replace(install, '''
    if os.Getenv("CENSUS_CAST_PROOF") != "skip-install" {
        l.relationViews = maps.Clone(relationViews)
    }
''', 1)
hook.write_text(source + "\n" + driver)
PY
go test -tags=census_overlay -overlay="$scratch/overlay.json" -c \
    -o "$scratch/cast.test" ./stage3/census/latent

failed=0
for mode in main head skip-install; do
    status=0
    CENSUS_CAST_PROOF="$mode" LATENT_FULL=0 LATENT_SPECULATIVE=0 LATENT_TAIL=0 \
        "$scratch/cast.test" -test.count=1 -test.v -test.run="^${test}$" \
        > "$scratch/$mode.log" 2>&1 || status=$?
    cat "$scratch/$mode.log"
    if [[ $mode == head && $status == 0 ]] && grep -Fq -- "--- PASS: $test (" "$scratch/$mode.log"; then
        printf 'PASS head clears the cast finding\n'
    elif [[ $mode != head && $status == 1 ]] &&
        grep -Fq -- "--- FAIL: $test (" "$scratch/$mode.log" &&
        grep -Fq -- "lowering " "$scratch/$mode.log" &&
        grep -Fq -- "optional-cast.ts:5:34: $reason" "$scratch/$mode.log"; then
        printf 'PASS %s reports the cast finding and fails %s\n' "$mode" "$test"
    else
        printf 'FAIL %s cast proof\n' "$mode"
        failed=1
    fi
done
exit "$failed"
