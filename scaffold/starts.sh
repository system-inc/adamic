# Every start today's floor sees in each package, with its judgment, kept as starts.json.gz. Sourced in a Loom job after
# go/setup/sandboxed-job.sh, and never landed.
python3 -I scaffold/map-probe.py "$PWD" || exit 1
git add go
git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "the probe" || exit 1
go run ./go/command/steward/unit_key/cmd/map_starts > starts.json || exit 1
gzip -9 starts.json
ls -l starts.json.gz
