#!/usr/bin/env bash
# go test's -exec: <logs> <tree> <test binary> [arguments]. It runs the binary in this same process, its test log named
# by its package's directory under <logs>, and asks again while the binary is still held open for writing, as go itself
# does for a binary it runs with no -exec.
logs=$1 tree=$2 binary=$3
shift 3
directory="$logs/${PWD#"$tree"}"
mkdir -p "$directory" || exit 125
shopt -s execfail
for attempt in 1 2 3 4 5 6 7 8 9 10; do
	exec "$binary" "-test.testlogfile=$directory/testlog.txt" "$@"
	echo "test-log-exec: attempt $attempt couldn't start $binary" >&2
	sleep 0.2
done
exit 126
