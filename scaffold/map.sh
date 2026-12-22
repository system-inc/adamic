#!/usr/bin/env bash
# The kit of the compiler map's measure (#0g4eykb): `bash scaffold/map.sh starts`. Never landed.
set -u
case "${1:-}" in
starts)
  go build -o "$TMPDIR/map_starts" ./go/command/steward/unit_key/cmd/map_starts || { echo "FAIL the probe doesn't build"; exit 1; }
  "$TMPDIR/map_starts" > starts.json || { echo "FAIL the probe"; exit 1; }
  gzip -9 starts.json; ls -l starts.json.gz
  ;;
outside)
  # Every package, by its test binary, whose closure holds a package of another module that starts processes, and each
  # of our own files that starts one in a way the floor has no sink for.
  go list -deps -test -json=ImportPath,Imports,Standard,Module,ForTest ./go/... > deps.json || exit 1
  python3 -I - <<'PY'
import json, collections
decoder, text, at, packages = json.JSONDecoder(), open('deps.json').read(), 0, {}
while at < len(text):
    while at < len(text) and text[at].isspace(): at += 1
    if at >= len(text): break
    value, at = decoder.raw_decode(text, at); packages[value['ImportPath']] = value
ours = 'github.com/system-inc/adamic/go'
starters = {name for name, value in packages.items() if not value.get('Standard') and not name.startswith(ours) and set(value.get('Imports') or []) & {'os/exec'}}
print('outside packages that import os/exec:', sorted(starters))
for name in sorted(packages):
    if not name.endswith('.test') or not name.startswith(ours): continue
    seen, queue, via = {name}, [name], {}
    while queue:
        each = queue.pop()
        for imported in packages.get(each, {}).get('Imports') or []:
            if imported not in seen:
                seen.add(imported); via[imported] = each; queue.append(imported)
    found = sorted(seen & starters)
    if found: print('OUTSIDE', name[len(ours) - 2:-5], [each.split('/')[-1] + ' by ' + via[each].split('adamic/')[-1] for each in found])
PY
  ;;
replay)
  go build -o "$TMPDIR/map_replay" ./go/command/steward/unit_key/cmd/map_replay || { echo "FAIL the replay doesn't build"; exit 1; }
  "$TMPDIR/map_replay" scaffold/maps.json > held.json 2> "$TMPDIR/held.err"; code=$?
  cat "$TMPDIR/held.err"; [ "$code" = 0 ] || exit 1
  gzip -9 held.json; ls -l held.json.gz
  ;;
*) echo "no mode"; exit 2 ;;
esac
echo KIT PASS
