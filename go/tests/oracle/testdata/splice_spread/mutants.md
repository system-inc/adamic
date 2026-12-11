# Mutants of splice with a spread among its items (#p1qw4kf)

The test is go/tests/oracle/splice_spread_test.go, `TestSpliceSpread`. Each mutant is one exact line of
`go/compiler/lower/lowering_array_call_arguments.go` or `go/compiler/lower/object.go` replaced, run alone with the unmutated head
beside it, then put back byte for byte. They were run on Loom's J-08zxgw8 (F64, at ab14a158): unmutated, all six
programs pass; mutated, each goes red on exactly the programs named below, on release, sanitized and the JavaScript
backend alike, and every other program stays green.

## M1: the insertion index taken from the raw start

```go
at := ir.Binary{Operator: ir.Add, Left: builder.read(index), Right: builder.read(position)}
```

becomes

```go
at := ir.Binary{Operator: ir.Add, Left: start, Right: builder.read(position)}
```

Red: `TestSpliceSpread/bounds.ts`, alone. values.splice(-1, 0, ...[8, 9]) inserts 8 at -1, which the runtime resolves to
index 2, then 9 at -1 + 1, which is 0, and prints `[9,0,1,2,8,3]` where Node prints `[0,1,2,8,9,3]`. A NaN or a negative infinite start
inserts every item at 0, reversed.

## M2: the removal done after the insertion

```go
builder.body = append(builder.body, removal, insertion)
```

becomes

```go
builder.body = append(builder.body, insertion, removal)
```

Red: `TestSpliceSpread/bounds.ts`, `empty_and_count.ts`, `mixed.ts` and `self.ts`, each with a count over 0: the
removal at the resolved index takes the items just inserted, not what was there: `[0,1,2,3]` spliced at 1, 1 with
`7, ...[]` gives back `[7]` and leaves `[0,1,2,3]`, where Node gives back `[1]` and leaves `[0,7,2,3]`. `site_shape.ts`
and `stop_representation.ts` stay green, the one's count 0 and the other a stop.

## M3: the spread expanded after the removal

```go
builder := lowering.libraryArrayBuilder([]ir.Expression{array, arguments[0], arguments[1], packed})
```

becomes, for a splice whose only item is one spread, the spread's source handed to the helper as it is, so its
elements are read after the removal and while the insertion grows it:

```go
unpacked := ir.Expression(packed)
if len(packed.Elements) == 1 && packed.Spread[0] {
	unpacked = packed.Elements[0]
}
builder := lowering.libraryArrayBuilder([]ir.Expression{array, arguments[0], arguments[1], unpacked})
```

Red: `TestSpliceSpread/self.ts`, alone. values.splice(1, 0, ...values) on `[1,2,3]` reads values[1] after 1 went in at 1,
and prints `[1,1,1,1,2,3]` where Node prints `[1,1,2,3,2,3]`. The programs whose spread source the splice doesn't
touch stay green, and so does `mixed.ts`, whose items are more than one.

## M4: the spread-aware arm dropped

```go
if name == "splice" && arraySpliceSpreads(node.AsCallExpression().Arguments.Nodes) {
```

becomes

```go
if false && name == "splice" && arraySpliceSpreads(node.AsCallExpression().Arguments.Nodes) {
```

Red: `TestSpliceSpread/site_shape.ts`, and every other program with a spread, as a stop: the old per-item lowering
reaches the spread and stops with NotYet "a SpreadElement" (site_shape.ts:20:31). `stop_representation.ts` went red
too, stopping at the same words, not push's, until #ppkjh2p stopped each function where it's seen as a named
object, ahead of either; it stays green under this mutant now.

## M5: the removal before the packing

The helper's count argument becomes the removal itself, `ir.ArraySplice{Array: array, Start: arguments[0], Count: arguments[1], ...}`, evaluated before the packed items, so the array changes before every item has run, as JavaScript never does.

Red (J-61pzv5y): `TestSpliceSpread/throwing.ts`, `self.ts`, `bounds.ts` and `mixed.ts`. In throwing.ts the removal has run when `boom()` throws, so the array the catch prints has lost its count where Node's hasn't. M3 leaves throwing.ts green: it unpacks a sole spread only, and each throwing call holds a spread and a plain item, so M5 is the mutant Compiler's throwing pin turns red, and M2 (insertion before the removal) reds it too.
