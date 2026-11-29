#!/usr/bin/env bash
# #8nj5pn4, scratch, never to land: narrowed_arm_read's M1 at main bb92848e, after road 1 (4ae0bcb3). The pins at main
# first, then M1 (readFieldSlot's guard made the bare slot), then the pins under it, then the file put back and checked.
set -u
source cloud/sandboxed-job.sh && echo "PASS sandboxed-job" || { echo "FAIL sandboxed-job"; exit 1; }
work="${LOOM_JOB_SCRATCH:-$TMPDIR}/m1"
mkdir -p "$work" && echo "PASS mkdir $work" || { echo "FAIL mkdir"; exit 1; }
sandboxed_npm stage3/api stage3/typescript > "$work/npm.log" 2>&1 && echo "PASS npm" || { echo "FAIL npm"; tail -20 "$work/npm.log"; exit 1; }
sandboxed_products ./internal/oracle > "$work/products.log" 2>&1 && echo "PASS products" || { echo "FAIL products"; tail -20 "$work/products.log"; exit 1; }
pins() { go test -count=1 -timeout 30m -run '^TestNarrowedArmReadStopsOrAgrees$' ./internal/oracle/ -v > "$1" 2>&1; echo "exit=$?"; sed -nE 's/^ *--- (PASS|FAIL): ([^ ]+).*/\1 \2/p' "$1"; grep -E '_test.go:[0-9]+:' "$1" | grep -v 'gate cache' | head -12 | cut -c1-400; }
echo "== pins at main"
pins "$work/main.log"
file=internal/native/emit_objects.go
cp "$file" "$work/emit_objects.go.head"
python3 -I - "$file" <<'PY'
import sys
path = sys.argv[1]
old = '\t\t\treturn e.uniformFieldGuard(object, name, slot, fmt.Sprintf("adamic_object_data_field(%s, %s, &%s)", object, cString(name), e.cache()))\n'
new = '\t\t\treturn slot\n'
text = open(path).read()
if text.count(old) != 1:
    print(f"FAIL mutant: the line occurs {text.count(old)} times"); sys.exit(1)
open(path, "w").write(text.replace(old, new))
print("PASS mutant line replaced once")
PY
echo "== pins under M1"
pins "$work/m1.log"
cp "$work/emit_objects.go.head" "$file"
cmp -s "$work/emit_objects.go.head" "$file" && echo "PASS restored $file" || echo "FAIL restore"
echo VERDICT printed
