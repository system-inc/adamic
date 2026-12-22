#!/usr/bin/env bash
# Proof kit of unit-keys/positional-inputs (#0g4eykb): `bash scaffold/proof.sh tests|mutants|keys|cohere`. Never landed.
source scaffold/common.sh
keyer=go/command/steward/unit_key
sites=$keyer/build_sites
floor=$keyer/build_floor
walks='^TestBuildSiteAProductsInputsThatNameNoFieldAreUnread$'
declared='^TestBuildSiteATypeOfAProductsInputsIsUnreadWhereItsDeclared$'
wide='^TestAProductsInputsThatNameNoFieldKeyTheUnitWide$'
case "$mode" in
tests)
  formatted $keyer
  step vet go vet ./go/command/steward/...
  step new-tests go test -count=1 -v -run "$walks|$declared|$wide" ./$sites/ ./$floor/
  grep -E "^\s*--- |^ok" "$TMPDIR/step-new-tests.log"
  step tests go test -count=1 ./go/command/steward/...
  grep -E "^(ok|FAIL)" "$TMPDIR/step-tests.log"
  # The fixtures against main's walker: what the change closes, each test red.
  cp $sites/walk_scope.go "$TMPDIR/walk_scope.keep"; cp $sites/walk_group.go "$TMPDIR/walk_group.keep"
  cp scaffold/old/$sites/walk_scope.go.old $sites/walk_scope.go; cp scaffold/old/$sites/walk_group.go.old $sites/walk_group.go
  if go test -count=1 -run "$walks|$declared|$wide" ./$sites/ ./$floor/ > "$TMPDIR/main-walker.log" 2>&1; then
    echo "FAIL main's walker passes the new tests"; failed=1
  else echo "PASS main's walker red:"; grep -E "^\s*(--- FAIL|.*_test\.go:[0-9]+:)" "$TMPDIR/main-walker.log" | cut -c1-300; fi
  cp "$TMPDIR/walk_scope.keep" $sites/walk_scope.go; cp "$TMPDIR/walk_group.keep" $sites/walk_group.go
  ;;
mutants)
  positional='} else if inputsLiteral && index == 0 {'
  mutant positional-passed-over "$sites/walk_scope.go" ./$sites/ "$walks" "$positional" '} else if false && index == 0 {'
  mutant positional-passed-over-floor "$sites/walk_scope.go" ./$floor/ "$wide" "$positional" '} else if false && index == 0 {'
  mutant own-type-alone "$sites/walk_scope.go" ./$sites/ "$walks" 'scope.inputsType(literalType(stack))' 'scope.inputsType(typed.Type)'
  mutant pointer-kept "$sites/walk_scope.go" ./$sites/ "$walks" 'return pointer.X' 'return pointer'
  mutant key-read-as-value "$sites/walk_scope.go" ./$sites/ "$walks" 'if keyed.Key == ast.Expr(literal) {' 'if keyed.Key == nil {'
  spec='if scope.holdsInputs(typed.Type) {'
  mutant declaration-passed-over "$sites/walk_scope.go" ./$sites/ "$declared" "$spec" 'if false {'
  mutant declaration-passed-over-floor "$sites/walk_scope.go" ./$floor/ "$wide" "$spec" 'if false {'
  mutant package-types-uncollected "$sites/walk_group.go" ./$sites/ "$declared" ' && (typed.Tok == token.VAR || typed.Tok == token.TYPE) {' ' && typed.Tok == token.VAR {'
  mutant map-unread "$sites/walk_scope.go" ./$sites/ "$declared" '\tcase *ast.MapType:\n\t\treturn scope.holdsInputs(typed.Value)\n' ''
  mutant pointer-unread "$sites/walk_scope.go" ./$sites/ "$declared" '\tcase *ast.StarExpr:\n\t\treturn scope.holdsInputs(typed.X)\n' ''
  field='return len(field.Names) == 0 && scope.holdsInputs(field.Type)'
  mutant embedded-unread "$sites/walk_scope.go" ./$sites/ "$declared" "$field" 'return false'
  mutant named-field-read "$sites/walk_scope.go" ./$sites/ "$declared" "$field" 'return scope.holdsInputs(field.Type)'
  ;;
compile)
  # Does a literal take an embedded struct's promoted field as its key, at the toolchain go.mod names?
  grep -E "^(go|toolchain) " go.mod; go version
  probe=go/internal/embedded_probe
  mkdir -p $probe/held
  printf '%s\n' 'package held' '' 'import "github.com/system-inc/adamic/go/compiler/build_cache"' '' \
    'type Recipe struct{ build_cache.Inputs }' '' 'type Pointing struct{ *build_cache.Inputs }' > $probe/held/held.go
  ask() { # <name> <statements>: a main package that never imports build_cache
    mkdir -p "$probe/$1"
    printf '%s\n' 'package main' '' 'import (' '	"fmt"' '' '	"github.com/system-inc/adamic/go/internal/embedded_probe/held"' ')' '' 'func main() {' "$2" '}' > "$probe/$1/main.go"
    if go build -o "$TMPDIR/probe-$1" "./$probe/$1" > "$TMPDIR/probe-$1.log" 2>&1; then echo "COMPILES $1: runs and prints $("$TMPDIR/probe-$1" 2>&1 | head -1)"
    else echo "REFUSED $1: $(grep -v '^#' "$TMPDIR/probe-$1.log" | head -3 | tr '\n' ' ')"; fi
  }
  ask control '	fmt.Println(len(held.Recipe{}.Files))'
  ask literal-value '	recipe := held.Recipe{Files: []string{"a/one.txt"}}; fmt.Println(recipe.Files)'
  ask literal-pointer '	recipe := held.Pointing{Files: []string{"a/one.txt"}}; fmt.Println(recipe.Files)'
  ask assigned '	recipe := held.Recipe{}; recipe.Files = []string{"a/one.txt"}; fmt.Println(recipe.Files)'
  grep -q . "$TMPDIR/probe-control" || { echo "FAIL the control didn't compile"; failed=1; }
  ;;
search)
  # Every use of Inputs.Files, by type, in a Go file under go/ that doesn't import build_cache.
  mkdir -p go/internal/files_probe && cp scaffold/files_probe.go.txt go/internal/files_probe/main.go
  step build-search go build -o "$TMPDIR/files_probe" ./go/internal/files_probe
  for system in linux/amd64 darwin/arm64; do
    echo "== $system"
    GOOS="${system%/*}" GOARCH="${system#*/}" "$TMPDIR/files_probe" || { echo "FAIL search $system"; failed=1; }
  done
  ;;
keys) keys_equal ;;
cohere) cohere_zero ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
