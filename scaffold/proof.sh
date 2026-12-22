#!/usr/bin/env bash
# Proof kit of unit-keys/order-missing-refuses (#0g4eykb): `bash scaffold/proof.sh tests|mutants|keys|cohere`. Never landed.
source scaffold/common.sh
keyer=go/command/steward/unit_key
suite=go/command/steward/whole_suite
audit=go/command/steward/audit_reads
unit='^TestATreeWithAProductTestNeedsItsOwnCompilerMapAndProductOrder$'
policy='^TestVerdictsPolicyKeysAChangeThatAddsTheProductOrderAndRefusesOneThatDeletesIt$'
opens='^TestOpenKeysRefusesACheckoutThatLostItsProductOrder$'
case "$mode" in
tests)
  formatted $keyer $suite $audit
  step vet go vet ./go/command/steward/...
  step new-tests go test -count=1 -v -run "$unit|$policy|$opens" ./$keyer/ ./$suite/ ./$audit/
  grep -E "^\s*--- |^ok" "$TMPDIR/step-new-tests.log"
  step tests go test -count=1 ./go/command/steward/...
  grep -E "^(ok|FAIL)" "$TMPDIR/step-tests.log"
  step censuses go test -count=1 ./go/internal/compiler_census/ ./go/internal/reads_lines/... ./go/command/adamic_gate/parallel_census/
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  step generators-unchanged git diff --exit-code --stat -- go/command/steward/policy/
  ;;
mutants)
  asked='if missingError := refuseMissingPolicy(tree, policy); missingError != nil {'
  dropped='if missingError := refuseMissingPolicy(tree, policy); false && missingError != nil {'
  mutant refusal-dropped "$keyer/keyer.go" ./$keyer/ "$unit" "$asked" "$dropped"
  mutant refusal-dropped-audit "$keyer/keyer.go" ./$audit/ "$opens" "$asked" "$dropped"
  mutant compiler-map-unasked "$keyer/product_tests.go" ./$keyer/ "$unit" 'if compilers == nil {' 'if false && compilers == nil {'
  order='if waits == nil {'
  asked_too='if waits == nil || len(policy.BaseProductOrder) == 0 {'
  stands_in='if waits == nil && len(policy.BaseProductOrder) == 0 {'
  mutant base-asked-too "$keyer/product_tests.go" ./$keyer/ "$unit" "$order" "$asked_too"
  mutant base-asked-too-suite "$keyer/product_tests.go" ./$suite/ "$policy" "$order" "$asked_too"
  mutant base-stands-in "$keyer/product_tests.go" ./$keyer/ "$unit" "$order" "$stands_in"
  mutant base-stands-in-suite "$keyer/product_tests.go" ./$suite/ "$policy" "$order" "$stands_in"
  mutant prefix-is-a-product-test "$keyer/product_tests.go" ./$keyer/ "$unit" \
    'if isFunction && function.Recv == nil && strings.HasPrefix(function.Name.Name, productTestPrefix) {' 'if isFunction {'
  mutant testdata-read "$keyer/product_tests.go" ./$keyer/ "$unit" 'element == "testdata" || ' ''
  mutant unparsed-holds-none "$keyer/product_tests.go" ./$keyer/ "$unit" 'return "", parseError' 'return "", nil'
  mutant waitless-order-holds-none "$keyer/settle_waits.go" ./$keyer/ "$unit" 'return order.Waits, nil' 'return maps.Collect(maps.All(order.Waits)), nil'
  mutant packageless-map-holds-none "$keyer/keyer.go" ./$keyer/ "$unit" 'return compilerMap.Packages, nil' 'return maps.Collect(maps.All(compilerMap.Packages)), nil'
  python3 -I - $audit/audit_reads.mutants.md > "$TMPDIR/rows" <<'PY'
import sys
for line in open(sys.argv[1]):
    cells = [cell.strip().strip("`") for cell in line.strip().strip("|").split("|")]
    if len(cells) == 5 and cells[2].endswith(".patch"):
        print(cells[2], cells[3])
PY
  [ "$(wc -l < "$TMPDIR/rows")" -eq 16 ] || { echo "FAIL the declaration holds $(wc -l < "$TMPDIR/rows") rows, want 16"; failed=1; }
  while read -r patch test_name; do
    name="$(basename "$patch" .patch)"
    git apply "$patch" || { echo "FAIL declared $name: its patch doesn't apply"; failed=1; continue; }
    if go test -count=1 -run "^$test_name\$" ./$audit/ > "$TMPDIR/declared-$name.log" 2>&1; then echo "FAIL declared $name survived"; failed=1
    elif grep -q -- "--- FAIL: $test_name (" "$TMPDIR/declared-$name.log"; then echo "PASS declared $name red on $test_name"
      [ "$name" = missing-order-holds-no-waits ] && grep "_test.go:" "$TMPDIR/declared-$name.log"
    else echo "FAIL declared $name failed some other way"; tail -20 "$TMPDIR/declared-$name.log"; failed=1; fi
    git apply -R "$patch" || { echo "FAIL declared $name: its patch doesn't come back out"; failed=1; }
  done < "$TMPDIR/rows"
  ;;
keys)
  keys_equal
  # The real tree with each file lost alone, then holding {} alone: each refused, naming that file and not the other.
  order=go/command/steward/policy/product-order.json; map=go/command/steward/policy/compiler-dependencies.json
  for lost in "$order $map" "$map $order"; do
    set -- $lost
    cp "$1" "$TMPDIR/policy.keep"
    for way in missing empty-object; do
      if [ $way = missing ]; then git rm -q "$1"; else printf '{}\n' > "$1"; git add "$1"; fi
      commit "$way $1"
      if "$TMPDIR/unit_keys-new" -floor none > "$TMPDIR/lost.jsonl" 2> "$TMPDIR/lost.err"; then
        echo "FAIL the tree with $1 $way is keyed"; failed=1
      elif grep -q "$1 is missing or holds no" "$TMPDIR/lost.err" && ! grep -q "$2" "$TMPDIR/lost.err"; then
        echo "PASS $way refused: $(cut -c1-400 "$TMPDIR/lost.err")"
      else echo "FAIL $way refused some other way: $(tail -3 "$TMPDIR/lost.err")"; failed=1; fi
    done
    cp "$TMPDIR/policy.keep" "$1"; git add "$1"; commit "$1 back"
  done
  ;;
cohere) cohere_zero ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
