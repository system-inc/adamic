# Who keys on the whole tree here, and why. Sourced in a Loom job after go/setup/sandboxed-job.sh, and never landed.
python3 -I scaffold/map-probe.py "$PWD" || exit 1
git add go
git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "the probe" || exit 1
go run ./go/command/steward/unit_key/cmd/map_starts > "$TMPDIR/starts.json" || exit 1
python3 -I -c 'import json, sys
wide = json.load(open(sys.argv[1]))["today"]
print("WIDE PACKAGES", len(wide))
for name, reasons in sorted(wide.items()):
    for reason in reasons: print("WIDE", name, "|", reason[:700])' "$TMPDIR/starts.json"
