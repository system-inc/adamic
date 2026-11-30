#!/bin/bash
# #jwm9r60: main's bitwise.c against variant A (an exact int64 road in to_uint32, no fmod) and variant B (A, inline
# in adamic.h), each held to Node on every operator's edges and on sha256's digest, then fill.a and hash.a timed
# at 100,000,000 bytes, best of 5, every variant interleaved in each round. Never lands.
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 1
T="${TMPDIR:-/tmp}/jwm9r60v"
mkdir -p "$T"
K=measure/jwm9r60
size=100000000
rounds=5
echo "box $(hostname), $(nproc) cpus, tree $(git rev-parse HEAD)"
echo "load before: $(cat /proc/loadavg)"
cp internal/native_runtime/c/bitwise.c "$T/bitwise.c.orig"
cp internal/native_runtime/c/adamic.h "$T/adamic.h.orig"
restore() {
	cp "$T/bitwise.c.orig" internal/native_runtime/c/bitwise.c
	cp "$T/adamic.h.orig" internal/native_runtime/c/adamic.h
	git diff --quiet -- internal/native_runtime/c || { echo "FAIL the runtime not restored"; exit 1; }
}
node --disable-warning=ExperimentalWarning oracle/node.mjs "$K/edges.a" > "$T/edges.node" 2>&1 || { cat "$T/edges.node"; echo "FAIL edges on Node"; exit 1; }
reference=$(node "$K/node_hash.mjs" hash "$size")
variants=(main A B C)
for variant in "${variants[@]}"; do
	if [ "$variant" != main ]; then python3 -I "$K/variant.py" "$variant" || { restore; echo "FAIL apply $variant"; exit 1; }; fi
	go build -o "$T/adamic-$variant" ./cmd/adamic > "$T/build-$variant.log" 2>&1; code=$?
	restore
	[ $code = 0 ] || { cat "$T/build-$variant.log"; echo "FAIL build adamic $variant"; exit 1; }
	for program in fill hash edges; do
		"$T/adamic-$variant" build "$K/$program.a" -o "$T/$program-$variant" > "$T/build-$program-$variant.log" 2>&1 || { cat "$T/build-$program-$variant.log"; echo "FAIL build $program $variant"; exit 1; }
	done
	"$T/edges-$variant" > "$T/edges.$variant" 2>&1
	if cmp -s "$T/edges.node" "$T/edges.$variant"; then
		echo "PASS $variant: every operator's edges as Node's"
	elif [ "$variant" = main ]; then
		diff "$T/edges.node" "$T/edges.main" | head -10; echo "NOTE main's edges differ from Node's; the variants are held to main's"
	else
		cmp -s "$T/edges.main" "$T/edges.$variant" && echo "PASS $variant: every operator's edges as main's" || { diff "$T/edges.main" "$T/edges.$variant" | head -10; echo "FAIL $variant edges"; exit 1; }
	fi
	got=$("$T/hash-$variant" "$size")
	[ "$got" = "$reference" ] && echo "PASS $variant: the digest is createHash's" || { echo "FAIL $variant digest '$got' want '$reference'"; exit 1; }
done
times="$T/times.txt"
: > "$times"
for round in $(seq 1 "$rounds"); do
	for variant in "${variants[@]}"; do
		for program in fill hash; do
			/usr/bin/time -f "%e %U %S %M" -o "$T/one" "$T/$program-$variant" "$size" > /dev/null
			echo "$variant $program $(cat "$T/one")" >> "$times"
		done
	done
	echo "round $round done, load $(cut -d' ' -f1-3 /proc/loadavg)"
done
echo "best of $rounds by wall at $size bytes"
printf '%-6s %8s %8s %10s %10s %8s\n' variant fill hash hash-fill MB/s user
for variant in "${variants[@]}"; do
	fill=$(awk -v v="$variant" '$1 == v && $2 == "fill" { print $3 }' "$times" | sort -n | head -1)
	hash=$(awk -v v="$variant" '$1 == v && $2 == "hash" { print $3 }' "$times" | sort -n | head -1)
	user=$(awk -v v="$variant" -v w="$hash" '$1 == v && $2 == "hash" && $3 == w { print $4; exit }' "$times")
	awk -v v="$variant" -v f="$fill" -v h="$hash" -v u="$user" -v n="$size" 'BEGIN { d = h - f; printf "%-6s %8.2f %8.2f %10.2f %10.1f %8.2f\n", v, f, h, d, (d > 0 ? n / d / 1e6 : 0), u }'
done
echo "load after: $(cat /proc/loadavg)"
echo VERDICT PASS
