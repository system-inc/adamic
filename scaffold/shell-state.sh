# What go test inherits in the old shell and in the restored one, then the one red test on an idle and on an overloaded
# box in this shell and in the restored one. Sourced in a Loom job after go/setup/sandboxed-job.sh, and never landed.
W=go/command/steward/whole_suite
cp scaffold/testdata/shell_state_test.go.txt $W/shell_state_test.go
export SHELL_STATE_TREE="$PWD" SHELL_STATE_SCRATCH="$TMPDIR/shell-state"
mkdir "$SHELL_STATE_SCRATCH"
go test -count=1 -v -timeout 40m -run '^TestBothShellsHandGoTestTheSame$' ./$W/ 2>&1 | tail -40 | cut -c1-420
rm $W/shell_state_test.go
round() {
	local name=$1 log="$TMPDIR/meter-$2.log" failed
	go test -count=20 -parallel 1 -timeout 40m -run '^TestNodeReadinessPython$' ./go/progress/meter/ > "$log" 2>&1
	failed=$(grep -c -- '^--- FAIL: TestNodeReadinessPython' "$log")
	echo "METER $name: $failed of 20 failed"
	grep -E 'AssertionError|TimeoutExpired' "$log" | cut -c1-330 | sort | uniq -c | sort -rn | head -3
}
round "idle, this shell" idle
busy=()
for count in $(seq 1 $(($(nproc) * 12))); do
	(while :; do :; done) &
	busy+=($!)
done
echo "$(nproc) cores, ${#busy[@]} busy loops"
round "overloaded, this shell" loaded
(
	. "$SHELL_STATE_SCRATCH/restored.sh"
	round "overloaded, the restored shell" restored
)
for pid in "${busy[@]}"; do kill "$pid" 2> /dev/null; done
echo SHELL STATE ENDED
