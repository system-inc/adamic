# Optional comparator mutants

Both runs used a Go overlay for internal/lower/object.go. The overlay JSON has a `Replace` map from that file's absolute path to the edited copy. The working-tree source retains the optional check.

## M1

Remove the `ir.If` with the `ir.IsUndefined` condition from the optional comparator's effects. Keep both operand declarations and the subsequent ArraySort.

```sh
go test -overlay=/tmp/adamic-cmp/M1.json ./internal/oracle/ -timeout 90m -count=1 -v -run '^TestSortOptionalComparator$/^absent\.ts$'
```

Exit 1. `TestSortOptionalComparator/absent.ts` failed on both backends. Sanitized native exited 1 with empty stdout and reported `adamic.h:382:18: runtime error: member access within null pointer of type 'adamic_closure' (aka 'struct adamic_closure')`. JavaScript exited 70, printed `before sort\n` to stdout, and reported `adamic: panic: TypeError: Cannot read properties of undefined (reading 'code')\n` on stderr.

## M2

Restore the function-value branch of `arraySort` from HEAD, between `if !ast.IsIdentifier(comparator) || !isFunction` and the named-comparator comment. Keep the current method argument so both callers still compile.

```sh
go test -overlay=/tmp/adamic-cmp/M2.json ./internal/oracle/ -timeout 90m -count=1 -v -run '^TestSortOptionalComparator$/^(present|tosorted)\.ts$'
```

Exit 1. `TestSortOptionalComparator/present.ts` at present.ts:11:29 and `TestSortOptionalComparator/tosorted.ts` at tosorted.ts:8:82 both failed during lowering with `stage 0 can't lower a comparator that isn't a function yet`.

The compile-time controls still passed on M2.

```sh
go test -overlay=/tmp/adamic-cmp/M2.json ./internal/oracle/ -timeout 90m -count=1 -v -run '^TestSortOptionalComparator$/^(written|notfunction)\.ts$'
```

Exit 0. Both `TestSortOptionalComparator/written.ts` and `TestSortOptionalComparator/notfunction.ts` passed.
