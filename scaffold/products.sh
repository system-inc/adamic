#!/usr/bin/env bash
# The products reader's dry run: `bash scaffold/products.sh`. A made-up cache of three products (a Go program that links
# the compiler, one that doesn't, and a text), a made-up settle of each and three packages' runs: one runs the first
# product, one opens the text and runs a program a compiler wrote in its scratch, one only looks for the second. Never
# landed.
set -u
gofmt -l go/command/steward/audit_reads | grep . && { echo "FAIL gofmt"; gofmt -d go/command/steward/audit_reads | head -40; exit 1; }
go vet ./go/command/steward/audit_reads/... && go test -count=1 ./go/command/steward/audit_reads/ || { echo "FAIL the audit's tests"; exit 1; }
go build -o "$TMPDIR/products" ./go/command/steward/audit_reads/cmd/products || { echo "FAIL the reader doesn't build"; exit 1; }
cache="$TMPDIR/made-up"; one=$(printf '1%.0s' $(seq 64)); two=$(printf '2%.0s' $(seq 64)); three=$(printf '3%.0s' $(seq 64))
mkdir -p "$cache/local/$one" "$cache/local/$two" "$cache/local/$three" "$TMPDIR/traces"
go build -o "$cache/local/$one/adamic" ./go/command/adamic && cp "$TMPDIR/products" "$cache/local/$two/tool" && echo text > "$cache/local/$three/lowered.c" || { echo "FAIL the made-up products"; exit 1; }
echo '{}' > "$cache/local/$one.json"
# run <label> <package> <lines>: one trace, go starting the package's test binary, which makes the calls given.
run() {
  { printf '100 execve("/usr/local/go/bin/go", 0x0, 0x0) = 0 <executed "/usr/local/go/bin/go">\n'
    printf '100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201\n201 chdir("/work/adamic/%s") = 0\n' "$2"
    printf '201 execve("/tmp/go-build1/b001/%s.test", 0x0, 0x0) = 0 <executed "/tmp/go-build1/b001/%s.test">\n' "${2##*/}" "${2##*/}"
    printf '%s\n' "$3"
    printf '201 +++ exited with 0 +++\n100 +++ exited with 0 +++\n'
  } | zstd -q -o "$TMPDIR/traces/x.$1.a1.trace.zst"
}
at() { printf '201 openat(AT_FDCWD, "%s", O_RDONLY|O_CLOEXEC) = 3<%s>' "$1" "$1"; }
for each in "settle.go__native.TestProduct_Compiler $one" "settle.go__native.TestProduct_Tool $two" "settle.go__lower.TestProduct_Lowered $three"; do
  set -- $each; run "$1" go/native "201 rename(\"$cache/local/.building-x\", \"$cache/local/$2\") = 0"
done
fork='201 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 202'
run tests.go__runs go/runs "$fork
202 execve(\"$cache/local/$one/adamic\", 0x0, 0x0) = 0 <executed \"$cache/local/$one/adamic\">
202 +++ exited with 0 +++"
run tests.go__opens go/opens "$(at "$cache/local/$three/lowered.c")
$fork
202 execve(\"/usr/bin/ld.lld\", 0x0, 0x0) = 0 <executed \"/usr/bin/ld.lld\">
202 openat(AT_FDCWD, \"/tmp/scratch-12345/a.out\", O_WRONLY|O_CREAT|O_TRUNC, 0777) = 3</tmp/scratch-12345/a.out>
202 +++ exited with 0 +++
201 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 203
203 execve(\"/tmp/scratch-12345/a.out\", 0x0, 0x0) = 0 <executed \"/tmp/scratch-12345/a.out\">
203 +++ exited with 0 +++"
run tests.go__looks go/looks "201 newfstatat(AT_FDCWD, \"$cache/local/$two\", 0x7ffd, 0) = 0"
"$TMPDIR/products" "$cache" "$TMPDIR/said.jsonl" 3 "$TMPDIR"/traces/*.trace.zst || { echo "FAIL the reader exits $?"; exit 1; }
cat "$TMPDIR/said.jsonl"
python3 -I - "$TMPDIR/said.jsonl" <<'PY' || { echo KIT FAIL; exit 1; }
import json, sys
rows = [json.loads(line) for line in open(sys.argv[1])]
products = {row["product"]["key"][0]: row["product"] for row in rows if "product" in row}
runs = {row["run"]["unit"].rsplit("/", 1)[1]: row["run"] for row in rows if "run" in row and ".tests." in row["run"]["trace"]}
one, two, three = "1" * 64, "2" * 64, "3" * 64
checks = {
    "three products and three package runs": len(products) == 3 and len(runs) == 3,
    "the first links the compiler": set(products["1"]["links"]) == {"adamic", "lower", "native"} and products["1"]["kinds"] == {"Go program": 1},
    "the second doesn't": not products["2"].get("links"),
    "each is named by the test that made it": [products[key]["names"][0].split(".")[3] for key in "123"] == ["TestProduct_Compiler", "TestProduct_Tool", "TestProduct_Lowered"],
    "the first package runs it": runs["runs"]["products"][one].get("ran") == ["adamic"],
    "the second opens the text alone": list(runs["opens"]["products"]) == [three] and "content" in runs["opens"]["products"][three]["ways"],
    "and runs what the linker wrote": runs["opens"]["ran"]["/tmp/scratch-N/a.out"].get("writer") == ["ld.lld"],
    "the third only looks": runs["looks"]["products"][two]["ways"] == ["lookup"],
}
for said, held in checks.items():
    print("PASS" if held else "FAIL", said)
sys.exit(0 if all(checks.values()) else 1)
PY
echo KIT PASS
