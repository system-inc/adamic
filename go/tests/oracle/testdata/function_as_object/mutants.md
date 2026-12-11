# Mutants for TestFunctionSeenAsObjectStops (#ppkjh2p)

## M1: the stop dropped

In `go/compiler/lower/lowering_invariance.go`'s `widenedPast`:

```go
if false && lowering.functionSeenAsObject(from, to) {
```

Red: `TestFunctionSeenAsObjectStops/e06.ts`, which lowers again, as on main, where the JavaScript backend printed
`undefined` for Node's `named` and native handed clang a closure in an object slot. Run by scratch-fnv/proof.sh on
J-8hj0c90 and J-hz367wt (Loom), each `PASS mutant M1 (the stop dropped) red`, with the test green at the head beside it.

## M2: the exemption back to every library type

`functionSeenAsObject` ends as it did at b27afecc, exempting any target a library declares:

```go
symbol := to.Symbol()
return symbol != nil && len(symbol.Declarations) != 0 && programDeclared(symbol)
```

Red: `TestFunctionSeenAsObjectStops/readonly.ts`, which lowers again. At b27afecc the JavaScript backend printed
`undefined` for Node's `named` and native failed at clang (J-0ae74sb, Compiler's probe). Run by scratch-fnv/proof.sh.
