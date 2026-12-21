#!/usr/bin/env bash
set -u
go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/head.jsonl" || { echo "FAIL head unit_keys"; exit 1; }
go run ./go/command/steward/unit_key_main/cmd/unit_keys -floor none > "$TMPDIR/main.jsonl" || { echo "FAIL main unit_keys"; exit 1; }
python3 -I - "$TMPDIR/head.jsonl" "$TMPDIR/main.jsonl" <<'PY'
import json, sys
def load(p):
    rows = {}
    summary = None
    for l in open(p):
        r = json.loads(l)
        if "summary" in r: summary = r["summary"]
        else: rows[r["package"]] = r.get("key") or ("REFUSED " + r.get("refusal", ""))
    return rows, summary
h, hs = load(sys.argv[1]); m, ms = load(sys.argv[2])
print("SUMMARY head", json.dumps(hs)); print("SUMMARY main", json.dumps(ms))
diff = [p for p in sorted(set(h) | set(m)) if h.get(p) != m.get(p)]
print("UNITS", len(h), len(m), "DIFFERENT", len(diff))
for p in diff: print("DIFF", p, m.get(p), h.get(p))
sys.exit(1 if diff else 0)
PY
r=$?; [ $r = 0 ] && echo "PASS keys equal" || echo "FAIL keys differ"; exit $r
