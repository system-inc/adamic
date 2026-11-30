#!/bin/bash
# #jwm9r60: how fast sha256.a hashes, natively, as its source on Node, through the JavaScript backend on Node, and
# against Node's own createHash, at E. coli's 4,600,000 bytes and at 100,000,000. Never lands. Run it from the
# repository's root on a quiet Linux box, with GNU time at /usr/bin/time, Go, clang and Node on the path.
#
# Each runner has two programs over the same xorshift32 bytes: a fill, which builds them and prints their checksum,
# and a hash, which does the same and then prints the digest too. The hash alone is the hash's wall less the fill's,
# and MB/s is the byte count over that, in millions of bytes a second. /usr/bin/time reads wall to 10 ms, so at
# 4,600,000 bytes a native difference of a few hundredths is coarse; 100,000,000 is the size to quote.
#
# Steps: build adamic, the two native binaries and the two JavaScript backend programs (the byte count is an
# argument, so each is built once for both sizes); at each size, every runner's digest and checksum the same as
# createHash's; then best of 5 rounds, every runner's fill and hash interleaved in each round.
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 1
T="${TMPDIR:-/tmp}/jwm9r60"
mkdir -p "$T"
K=measure/jwm9r60
sizes=(4600000 100000000)
rounds=5
failed=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; failed=1; }

echo "box $(hostname), $(nproc) cpus, $(uname -srm), tree $(git rev-parse HEAD)"
echo "node $(node --version), clang $(clang --version | head -1), $(go version)"
echo "load before: $(cat /proc/loadavg)"

if go build -o "$T/adamic" ./cmd/adamic > "$T/build_adamic.log" 2>&1; then pass "build adamic"; else cat "$T/build_adamic.log"; fail "build adamic"; echo "VERDICT FAIL"; exit 1; fi
for program in fill hash; do
	if "$T/adamic" build "$K/$program.a" -o "$T/$program" > "$T/build_$program.log" 2>&1; then
		pass "native build $program.a"
	else
		cat "$T/build_$program.log"; fail "native build $program.a"
	fi
	if "$T/adamic" js "$K/$program.a" > "$T/${program}_js.mjs" 2> "$T/js_$program.log"; then
		pass "JavaScript backend $program.a"
	else
		cat "$T/js_$program.log"; fail "JavaScript backend $program.a"
	fi
done
if [ "$failed" != 0 ]; then echo "VERDICT FAIL"; exit 1; fi

# A runner's command for a program (fill or hash) and a byte count, as words on one line.
command_for() {
	local runner=$1 program=$2 size=$3
	case "$runner" in
	native) echo "$T/$program $size" ;;
	source) echo "node --disable-warning=ExperimentalWarning oracle/node.mjs $K/$program.a $size" ;;
	javascript) echo "node --disable-warning=ExperimentalWarning oracle/node.mjs $T/${program}_js.mjs $size" ;;
	createHash) echo "node $K/node_hash.mjs $program $size" ;;
	esac
}
runners=(native source javascript createHash)

for size in "${sizes[@]}"; do
	# createHash's lines are the reference: the same bytes, Node's own SHA-256.
	reference_fill=$($(command_for createHash fill "$size"))
	reference_hash=$($(command_for createHash hash "$size"))
	echo "reference at $size: $reference_hash"
	for runner in native source javascript; do
		got_fill=$($(command_for "$runner" fill "$size") 2> "$T/check.err")
		got_hash=$($(command_for "$runner" hash "$size") 2>> "$T/check.err")
		if [ "$got_fill" = "$reference_fill" ] && [ "$got_hash" = "$reference_hash" ]; then
			pass "$runner at $size agrees with createHash"
		else
			cat "$T/check.err"
			fail "$runner at $size: fill '$got_fill' hash '$got_hash', want '$reference_fill' and '$reference_hash'"
		fi
	done
done
if [ "$failed" != 0 ]; then echo "VERDICT FAIL"; exit 1; fi

# Every timed run is a line: size runner program wall user sys peak_kb.
times="$T/times.txt"
: > "$times"
for round in $(seq 1 "$rounds"); do
	for size in "${sizes[@]}"; do
		for runner in "${runners[@]}"; do
			for program in fill hash; do
				if /usr/bin/time -f "%e %U %S %M" -o "$T/one.time" $(command_for "$runner" "$program" "$size") > /dev/null 2> "$T/one.err"; then
					echo "$size $runner $program $(cat "$T/one.time")" >> "$times"
				else
					cat "$T/one.err"
					fail "round $round: $runner $program at $size exited nonzero"
				fi
			done
		done
	done
	echo "round $round done, load $(cut -d' ' -f1-3 /proc/loadavg)"
done
if [ "$failed" = 0 ]; then pass "$rounds rounds timed"; fi

echo
echo "best of $rounds by wall; peak is the process's maximum resident set"
printf '%-10s %-11s %9s %9s %10s %9s %10s %10s %9s %10s\n' bytes runner "fill s" "hash s" "hash user" "hash sys" "hash peak" "fill peak" "hash-fill" "MB/s"
for size in "${sizes[@]}"; do
	for runner in "${runners[@]}"; do
		best_fill=$(awk -v s="$size" -v r="$runner" '$1 == s && $2 == r && $3 == "fill" { print $4, $5, $6, $7 }' "$times" | sort -n -k1,1 | head -1)
		best_hash=$(awk -v s="$size" -v r="$runner" '$1 == s && $2 == r && $3 == "hash" { print $4, $5, $6, $7 }' "$times" | sort -n -k1,1 | head -1)
		if [ -z "$best_fill" ] || [ -z "$best_hash" ]; then
			fail "no timing for $runner at $size"
			continue
		fi
		read -r fill_wall _ _ fill_peak <<< "$best_fill"
		read -r hash_wall hash_user hash_sys hash_peak <<< "$best_hash"
		awk -v size="$size" -v runner="$runner" -v fw="$fill_wall" -v hw="$hash_wall" -v hu="$hash_user" -v hs="$hash_sys" -v hp="$hash_peak" -v fp="$fill_peak" 'BEGIN {
			difference = hw - fw
			rate = difference > 0 ? sprintf("%.1f", size / difference / 1000000) : "n/a"
			printf "%-10s %-11s %9.2f %9.2f %10.2f %9.2f %7.1f MB %7.1f MB %9.2f %10s\n", size, runner, fw, hw, hu, hs, hp / 1024, fp / 1024, difference, rate
		}'
	done
done
echo
echo "load after: $(cat /proc/loadavg)"
if [ "$failed" = 0 ]; then echo "VERDICT PASS"; else echo "VERDICT FAIL"; fi
