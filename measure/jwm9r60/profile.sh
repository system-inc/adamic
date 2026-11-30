#!/bin/bash
# #jwm9r60: where native sha256.a's time goes (3.7 MB/s against 133 on Node for the same source, J-d8m9jx2), and why
# its fill is 10x Node's. The emitted C of the fill's loop, the checksum's and compress's, the counted build's counts,
# and a perf profile when the box allows one. Never lands.
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 1
T="${TMPDIR:-/tmp}/jwm9r60p"
mkdir -p "$T"
K=measure/jwm9r60
echo "box $(hostname), $(nproc) cpus, load $(cut -d' ' -f1-3 /proc/loadavg), tree $(git rev-parse HEAD)"
go build -o "$T/adamic" ./cmd/adamic > "$T/b.log" 2>&1 && echo "PASS build adamic" || { cat "$T/b.log"; echo "FAIL build"; exit 1; }
for program in fill hash; do
	"$T/adamic" c "$K/$program.a" > "$T/$program.c" 2> "$T/$program.c.err" && echo "PASS emit $program.c ($(wc -l < "$T/$program.c") lines)" || { cat "$T/$program.c.err"; echo "FAIL emit $program"; }
done
# A function's emitted body: from the line defining a name that contains the word, to the closing brace at column 0.
body() {
	awk -v word="$2" '
		!inside && $0 ~ "^[a-z].*" word ".*\\(.*\\) *\\{ *$" { inside = 1; lines = 0 }
		inside { print; lines++; if ($0 ~ /^\}/ || lines > 260) { inside = 0; print "----" } }
	' "$1"
}
echo "=== fill.c: filledBytes"; body "$T/fill.c" filledBytes
echo "=== fill.c: checksum"; body "$T/fill.c" checksum
echo "=== hash.c: compress"; body "$T/hash.c" compress
echo "=== hash.c: rotateRight"; body "$T/hash.c" rotateRight
for program in fill hash; do
	"$T/adamic" build "$K/$program.a" -o "$T/$program" > /dev/null 2>&1 || echo "FAIL build $program"
	"$T/adamic" build "$K/$program.a" -o "$T/$program.counted" --count > /dev/null 2>&1 || echo "FAIL counted build $program"
	echo "=== counted $program at 4600000"
	"$T/$program.counted" 4600000 > "$T/$program.counted.out" 2> "$T/$program.counted.err"; echo "exit $?"
	cat "$T/$program.counted.out" "$T/$program.counted.err" | tail -25
done
if command -v perf > /dev/null; then
	echo "=== perf: $(perf --version 2>&1), paranoid $(cat /proc/sys/kernel/perf_event_paranoid 2>/dev/null)"
	for program in fill hash; do
		perf stat -e instructions:u,cycles:u -x, -o "$T/$program.stat" "$T/$program" 4600000 > /dev/null 2>&1 && cat "$T/$program.stat" || echo "perf stat refused for $program"
		if perf record -q -g -o "$T/$program.data" "$T/$program" 4600000 > /dev/null 2> "$T/$program.rec.err"; then
			perf report -i "$T/$program.data" --stdio --no-children --sort symbol 2>/dev/null | grep -vE '^\s*$|^#' | grep -E '%' | head -25
			perf annotate -i "$T/$program.data" --stdio 2>/dev/null | grep -E '^\s+[0-9]+\.[0-9]+' | sort -rn | head -30
		else
			echo "perf record refused for $program: $(head -3 "$T/$program.rec.err")"
		fi
	done
else
	echo "no perf on this box"
fi
echo VERDICT PASS
