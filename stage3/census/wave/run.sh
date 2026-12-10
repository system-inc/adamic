#!/usr/bin/env bash
# The per-head kit's apply, overlay and census steps, shared by whole and one-file runs.
set -euo pipefail
case $1 in
    apply)
        mkdir -p "$STAGE3_PRODUCT_STORE"
        key=$(bash stage3/apply.sh --key)
        flock "$STAGE3_PRODUCT_STORE/$key.lock" bash stage3/apply.sh "$2"
        ;;
    build)
        selected=$2
        scratch=$3
        latent="$scratch/latent-overlay"
        python3 -E -S -B measure/typescript/census/latent/make_overlay.py "$PWD" "$latent"
        # Keep the original kit's last-start marker when a pass times out.
        python3 -E -S -B - "$PWD" "$latent" <<'PY'
import json
from pathlib import Path
import sys

source, overlay = map(Path, sys.argv[1:])
original = source / "measure/typescript/census/latent/timing/timing.go"
replacement = overlay / "probe_timing.go"
text = original.read_text()
imports = '\t"encoding/json"\n'
start = '\twall, cpu := time.Now(), processCpuSeconds()\n'
assert text.count(imports) == text.count(start) == 1
text = text.replace(imports, imports + '\t"fmt"\n\t"os"\n')
text = text.replace(start, '\tfmt.Fprintf(os.Stderr, "unit-start\\t%s\\t%s\\n", file, where)\n' + start)
replacement.write_text(text)
manifest = overlay / "overlay.json"
data = json.loads(manifest.read_text())
assert str(original) not in data["Replace"]
data["Replace"][str(original)] = str(replacement)
manifest.write_text(json.dumps(data) + "\n")
PY
        gofmt -w "$latent/"*.go
        overlay=$latent
        if [[ $selected == entry ]]; then
            overlay="$scratch/entry-overlay"
            python3 -E -S -B measure/typescript/meter/entry_overlay.py "$latent" "$overlay"
            gofmt -w "$overlay/"*.go
        fi
        go list -deps -json=Dir,EmbedPatterns -overlay="$overlay/overlay.json" \
            ./measure/typescript/census/latent/tool > "$scratch/census-deps.json"
        go build -p "$GOMAXPROCS" -buildvcs=false -trimpath -overlay="$overlay/overlay.json" -o "$scratch/census" ./measure/typescript/census/latent/tool
        ;;
    pass)
        selected=$2 binary=$3 tree=$4 prefix=$5 file=${6:-}
        target="$tree/src/compiler"
        if [[ $selected == entry ]]; then target="$tree/src/tsc/tsc.ts"; fi
        export LATENT_ASSERT_NO_OUTPUT=1 LATENT_TAIL=1 LATENT_SPECULATIVE=0 CENSUS_MODULE_FORMAT=CommonJSBundle
        export LATENT_TIMES="$prefix.times.jsonl"
        limits=(--signal=KILL 50m)
        export LATENT_FULL=0
        unset LATENT_ONLY_FILE
        if [[ -n $file ]]; then
            export LATENT_FULL=1 LATENT_ONLY_FILE="$tree/$file"
            limits=(--signal=QUIT --kill-after=60s 25m)
        fi
        python3 -E -S -B - "$prefix.rss" timeout "${limits[@]}" "$binary" "$target" "$prefix.jsonl" <<'PYTHON'
from pathlib import Path
import resource
import subprocess
import sys

result = subprocess.call(sys.argv[2:])
peak = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
Path(sys.argv[1]).write_text(f"peak_rss_kib={peak}\n")
sys.exit(result if result >= 0 else 128 - result)
PYTHON
        ;;
    *)
        echo "unknown census step: $1" >&2
        exit 2
        ;;
esac
