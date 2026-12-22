#!/usr/bin/env bash
# A fill over the real tree with a planted failure and a planted flake (#q8sf9t5). A scaffold kit, never landed.
set -u
root="$(pwd -P)"
suites=go/command/steward/whole_suite
[ -f /opt/adamic-block/manifest.json ] && echo "the image names itself in its manifest" || echo "no manifest in the image"
[ -z "$(git status --porcelain --ignore-submodules)" ] || { echo "the tree isn't its commit"; git status --short | head; exit 1; }
printf '{"Replace":{"%s/%s/scaffold_real_test.go":"%s/scaffold/testdata/real_tree.go.txt"}}' "$root" "$suites" "$root" > "$TMPDIR/real.json"
SCAFFOLD_TREE="$root" go test -overlay "$TMPDIR/real.json" -count=1 -v -timeout 0 -run '^TestScaffoldRealTree$' "./$suites/" > "$TMPDIR/real.log" 2>&1
code=$?
grep -E 'REAL|Tests: |Steward|steward |--- (PASS|FAIL)|scaffold_real_test|_test.go:[0-9]+:' "$TMPDIR/real.log" | grep -vE 'reads: .* (read|listed) ' | cut -c1-420 | head -120
[ "$code" = 0 ] && echo KIT PASS || { tail -40 "$TMPDIR/real.log" | cut -c1-300; echo KIT FAIL; exit 1; }
