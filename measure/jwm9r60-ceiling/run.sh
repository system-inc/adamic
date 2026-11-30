#!/bin/bash
# #jwm9r60's ceiling row: how much of native sha256.a's time the compiler could take back, sized by hand-editing the
# C `adamic c` prints for measure/jwm9r60/hash.a and timing each edit. Never lands. Run it from the repository's root
# on a quiet Linux box, with GNU time at /usr/bin/time, Go, clang, Python 3 and Node on the path.
#
# E0 is the emitted C unchanged, E1 rotateRight inline without its stack check, E2 compress by hand in uint32_t with
# its bytes and state still read through the typed-array calls, E3 E2 with the block's bytes read straight from the
# data after one bounds check (edit.py says each). Every hash is built by cbuild, which builds C as `adamic build`
# does, and `adamic build`'s own hash binary is timed beside E0 to show the two match. fill is the baseline: the hash
# alone is a hash's wall less fill's, MB/s is the byte count over that, and saved is the share of E0's hash alone the
# variant no longer spends.
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 1
T="${TMPDIR:-/tmp}/jwm9r60c"
mkdir -p "$T"
K=measure/jwm9r60
C=measure/jwm9r60-ceiling
size=100000000
rounds=5
variants=(E0 E1 E2 E3)
failed=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; failed=1; }

echo "box $(hostname), $(nproc) cpus, $(uname -srm), tree $(git rev-parse HEAD)"
echo "node $(node --version), clang $(clang --version | head -1), $(go version), $(python3 --version)"
echo "load before: $(cat /proc/loadavg)"

for tool in adamic cbuild; do
	package=./cmd/adamic
	[ "$tool" = cbuild ] && package=./$C/cbuild
	if go build -o "$T/$tool" "$package" > "$T/build_$tool.log" 2>&1; then pass "build $tool"; else cat "$T/build_$tool.log"; fail "build $tool"; echo "VERDICT FAIL"; exit 1; fi
done

for program in fill hash; do
	if "$T/adamic" c "$K/$program.a" > "$T/$program.c" 2> "$T/c_$program.log"; then pass "adamic c $program.a"; else cat "$T/c_$program.log"; fail "adamic c $program.a"; fi
done
if [ "$failed" != 0 ]; then echo "VERDICT FAIL"; exit 1; fi

if "$T/cbuild" "$T/fill.c" "$T/fill" > "$T/cbuild_fill.log" 2>&1; then pass "cbuild fill"; else cat "$T/cbuild_fill.log"; fail "cbuild fill"; fi
for variant in "${variants[@]}"; do
	if ! python3 -I "$C/edit.py" "$variant" "$T/hash.c" "$T/hash-$variant.c" > "$T/edit_$variant.log" 2>&1; then
		cat "$T/edit_$variant.log"; fail "edit $variant"; continue
	fi
	# The edit's whole diff, kept for reading; E0's must be empty.
	diff "$T/hash.c" "$T/hash-$variant.c" > "$T/hash-$variant.diff"
	echo "edit $variant: $(grep -c '^[<>]' "$T/hash-$variant.diff") lines differ from the emitted C"
	if [ "$variant" = E0 ] && [ -s "$T/hash-$variant.diff" ]; then fail "E0 is not the emitted C"; fi
	if "$T/cbuild" "$T/hash-$variant.c" "$T/hash-$variant" > "$T/cbuild_$variant.log" 2>&1; then pass "cbuild hash $variant"; else cat "$T/cbuild_$variant.log"; fail "cbuild hash $variant"; fi
done
if "$T/adamic" build "$K/hash.a" -o "$T/hash-build" > "$T/build_hash.log" 2>&1; then pass "adamic build hash.a"; else cat "$T/build_hash.log"; fail "adamic build hash.a"; fi
if [ "$failed" != 0 ]; then echo "VERDICT FAIL"; exit 1; fi

# Node's createHash over the same bytes is the reference for every binary's line.
reference_fill=$(node "$K/node_hash.mjs" fill "$size")
reference_hash=$(node "$K/node_hash.mjs" hash "$size")
echo "reference at $size: $reference_hash"
got=$("$T/fill" "$size" 2> "$T/check.err")
if [ "$got" = "$reference_fill" ]; then pass "fill at $size agrees with Node"; else cat "$T/check.err"; fail "fill at $size: '$got', want '$reference_fill'"; fi
runners=(build "${variants[@]}")
for runner in "${runners[@]}"; do
	got=$("$T/hash-$runner" "$size" 2> "$T/check.err")
	if [ "$got" = "$reference_hash" ]; then pass "hash $runner at $size agrees with createHash"; else cat "$T/check.err"; fail "hash $runner at $size: '$got', want '$reference_hash'"; fi
done
if [ "$failed" != 0 ]; then echo "VERDICT FAIL"; exit 1; fi

# Every timed run is a line: runner wall user sys peak_kb, fill's runner named fill.
times="$T/times.txt"
: > "$times"
for round in $(seq 1 "$rounds"); do
	for runner in fill "${runners[@]}"; do
		binary="$T/hash-$runner"
		[ "$runner" = fill ] && binary="$T/fill"
		if /usr/bin/time -f "%e %U %S %M" -o "$T/one.time" "$binary" "$size" > /dev/null 2> "$T/one.err"; then
			echo "$runner $(cat "$T/one.time")" >> "$times"
		else
			cat "$T/one.err"
			fail "round $round: $runner exited nonzero"
		fi
	done
	echo "round $round done, load $(cut -d' ' -f1-3 /proc/loadavg)"
done
if [ "$failed" = 0 ]; then pass "$rounds rounds timed"; fi

best() { awk -v r="$1" '$1 == r { print $2, $3, $4, $5 }' "$times" | sort -n -k1,1 | head -1; }
read -r fill_wall _ _ _ <<< "$(best fill)"
read -r base_wall _ _ _ <<< "$(best E0)"
if [ -z "$fill_wall" ] || [ -z "$base_wall" ]; then fail "no timing for fill or E0"; echo "VERDICT FAIL"; exit 1; fi
echo
echo "best of $rounds by wall at $size bytes; fill $fill_wall s; build is adamic build's own binary, beside E0"
printf '%-7s %9s %10s %9s %10s %9s %8s\n' variant "hash s" "hash-fill" "MB/s" "hash user" "peak" saved
for runner in "${runners[@]}"; do
	line=$(best "$runner")
	if [ -z "$line" ]; then
		fail "no timing for $runner"
		continue
	fi
	read -r wall user _ peak <<< "$line"
	awk -v runner="$runner" -v w="$wall" -v u="$user" -v p="$peak" -v f="$fill_wall" -v b="$base_wall" -v n="$size" 'BEGIN {
		alone = w - f
		base = b - f
		rate = alone > 0 ? sprintf("%.1f", n / alone / 1000000) : "n/a"
		saved = base > 0 ? sprintf("%.1f%%", 100 * (base - alone) / base) : "n/a"
		printf "%-7s %9.2f %10.2f %9s %10.2f %6.1f MB %8s\n", runner, w, alone, rate, u, p / 1024, saved
	}'
done
echo
echo "load after: $(cat /proc/loadavg)"
if [ "$failed" = 0 ]; then echo "VERDICT PASS"; else echo "VERDICT FAIL"; fi
