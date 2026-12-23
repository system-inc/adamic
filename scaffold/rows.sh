# Each start that makes a package key on the whole tree here, as the row the baseline would name it by. Sourced in a Loom
# job after go/setup/sandboxed-job.sh, and never landed.
python3 -I scaffold/map-probe.py "$PWD" || exit 1
python3 -I - << 'PYTHON' || exit 1
path = 'go/command/steward/unit_key/cmd/map_starts/main.go'
text = open(path).read()
for old, new in (
    ('	Listed    string   `json:"listed,omitempty"`\n', '	Listed    string   `json:"listed,omitempty"`\n	CallHash  string   `json:"callHash"`\n'),
    ('Why: judged.Why, Listed: judged.Listed}', 'Why: judged.Why, Listed: judged.Listed, CallHash: site.CallHash}'),
):
    assert text.count(old) == 1, old
    text = text.replace(old, new)
open(path, 'w').write(text)
PYTHON
git add go
git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "the probe" || exit 1
go run ./go/command/steward/unit_key/cmd/map_starts > "$TMPDIR/starts.json" || exit 1
python3 -I - "$TMPDIR/starts.json" << 'PYTHON'
import json, os, sys
read = json.load(open(sys.argv[1]))
rows = set()
for unit in read["today"]:
    for start in read["starts"].get(unit, []):
        if start.get("why") and not start.get("listed"):
            rows.add((os.path.dirname(start["file"]), start["function"], start["callHash"], start["why"][:90]))
print("WIDE PACKAGES", sorted(read["today"]))
for row in sorted(rows):
    print("ROW", json.dumps(row))
PYTHON
