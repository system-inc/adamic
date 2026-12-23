#!/usr/bin/env bash
# Which of the machine's own files some packages' tests read inside a sealed job, said after each package, then what
# this machine's files are. Never landed.
source go/setup/sandboxed-job.sh || exit 1
sandboxed_repositories > /dev/null && sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null || exit 1
K="$TMPDIR/kept"; mkdir -p "$K"; bash scaffold/describe.sh "$K/machine.txt"
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
set -- $PACKAGES
sandboxed_products $(printf './%s/ ' "$@") > "$TMPDIR/settle.log" 2>&1 || { echo "the products didn't settle"; tail -20 "$TMPDIR/settle.log"; exit 1; }
echo "SETTLED at $SECONDS s"; : > "$K/reads.tsv"
for package in "$@"; do
  go test -count=1 -run '^$' "./$package/" > /dev/null 2>&1
  timeout --kill-after=20 400 strace -f --seccomp-bpf --decode-fds=path -q -e signal=none -s 4096 \
    -e trace=%file,getdents64,clone,clone3,fork,vfork -o "$TMPDIR/one.trace" go test -count=1 -timeout 0 "./$package/" > "$TMPDIR/said" 2>&1; code=$?
  zstd -q -f --rm "$TMPDIR/one.trace" -o "$TMPDIR/one.zst"
  python3 -I scaffold/system_reads.py "$package" "$TMPDIR/one.zst" > "$TMPDIR/one.tsv"; cat "$TMPDIR/one.tsv" >> "$K/reads.tsv"
  echo "PACKAGE $package exit $code at $SECONDS s: $(wc -l < "$TMPDIR/one.tsv") system files, $(cut -f4 "$TMPDIR/one.tsv" | cut -d/ -f2-4 | sort | uniq -c | sort -rn | head -6 | awk '{print $2" "$1}' | paste -sd, -)"
done
cut -f4 "$K/reads.tsv" | sort -u > "$TMPDIR/all"; echo "ALL $(wc -l < "$TMPDIR/all") files"
while read -r name; do dpkg -S "$(readlink -f "$name")" 2> /dev/null | cut -d: -f1 | head -1; done < "$TMPDIR/all" | sort | uniq -c | sort -rn | head -40 | sed 's/^/OWNER /'
tar -czf kept.tgz -C "$K" . && ls -la kept.tgz
