# Mutants for TestSortOptionalComparator (#v48gxes)

Each was run at the head through Loom (J-m81vz3v, the scratch script `scratch-cmp/mutants.sh` on 9e358443), with
`TestSortOptionalComparator` green at the head beside it.

## M1: the undefined test dropped

In `go/compiler/lower/object.go`'s `arraySort`, the optional comparator's test never stops:

```go
ir.If{Condition: ir.BooleanConstant{Value: false}, Then: []ir.Statement{
```

Red: `TestSortOptionalComparator/absent.ts`. Sanitized native exits 1 with UBSan's `member access within null pointer
of type 'adamic_closure'`, and the JavaScript backend exits 70 with a TypeError reading `code` off undefined, where
both should say `sort without a comparator isn't built yet (#v48gxes)`.

## M2: the optional branch removed

```go
if false && sorting && proven.Flags()
```

Red: `TestSortOptionalComparator/present.ts` and `/tosorted.ts`, which stop at compile time again as "a comparator
that isn't a function", as on main.
