# The meter's Node suite in today's own shell, under ever more load: does its one second run out, and what does it say?
# Sourced in a Loom job after go/setup/sandboxed-job.sh, and never landed.
go test -c -o "$TMPDIR/meter.test" ./go/progress/meter/ || exit 1
echo "node starts in: $(cd "$TMPDIR" && TIMEFORMAT=%R; time (node -e 0) 2>&1)"
for times in 40 100 200; do
	busy=()
	for count in $(seq 1 $(($(nproc) * times))); do
		(while :; do :; done) &
		busy+=($!)
	done
	log="$TMPDIR/clock-$times.log"
	(cd go/progress/meter && "$TMPDIR/meter.test" -test.run '^TestNodeReadinessPython$' -test.count=6 -test.timeout 20m > "$log" 2>&1)
	echo "CLOCK $times busy loops a core: $(grep -c -- '^--- FAIL: TestNodeReadinessPython' "$log") of 6 failed"
	grep -E 'AssertionError|TimeoutExpired|panic:' "$log" | cut -c1-420 | sort | uniq -c | sort -rn | head -4
	for pid in "${busy[@]}"; do kill "$pid" 2> /dev/null; done
	wait "${busy[@]}" 2> /dev/null
done
echo CLOCK ENDED
