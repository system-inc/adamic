#!/usr/bin/env bash
# Every package's key at this commit, with what holds it wide or from reuse. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/keys.jsonl" || exit 1
python3 -I - "$TMPDIR/keys.jsonl" <<'PY'
import json,sys
for l in open(sys.argv[1]):
    r=json.loads(l)
    if 'summary' in r: print('SUMMARY',json.dumps(r['summary'])); continue
    print('KEYED',json.dumps({k:(v if k=='package' else (len(v),v[:2]) if isinstance(v,list) else str(v)[:120]) for k,v in r.items() if k!='key'}))
PY
