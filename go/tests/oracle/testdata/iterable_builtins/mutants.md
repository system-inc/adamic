# Mutants for a built-in handed to an Iterable<T> parameter (#8vcnjma, wave 1)

Each mutant is an unapplied patch beside the fixtures, run as a Loom mutant job against the test it
names with `git apply <patch>` first. The oracle's test is go/tests/oracle/iterable_builtins_test.go,
and lower's is go/compiler/lower/iterable_builtins_test.go.

| Mutant | Edit | Red |
|---|---|---|
| The array arm chosen by the view's origins, not the heap kind | static_dispatch.mutant.patch: lower/iterable_views.go, `dispatchView`: `ir.ArrayIsArray{Value: ir.Box{Value: held}}` made `ir.BooleanConstant{Value: builtin.arrays && !builtin.collections}`, so a view only arrays feed still steps them, and one a Set feeds too never does | TestIterableBuiltins/set_and_array.a: native, sanitized and javascript exit with the dispatch's loud default, "compiler bug: the iterable view at ... holds a value no arm of its dispatch steps", at the array's call, where Node prints `arrrray`; and TestIterableBuiltinDispatchReadsTheHeapKind: no array test over the boxed holder. Every other fixture stays green, since each view in them is fed by arrays alone or by no array |
| forEach's Set flag taken from the view's declared type, not the proven origins (wave 2) | declared_set_flag.mutant.patch: lower/collection_views.go, `rewriteCollectionView`: MapForEach's `Set:        view.set` made `Set:        false`, which is what the view's declared type says, since a collection view names no Set | expected: TestIterableBuiltins/set_through_map_view.a, native and sanitized, where the callback's first argument is the Set's entry value slot rather than its key, against Node's `xx\|xx yy\|yy zz\|zz`; JavaScript stays green, since Node's own Set.forEach hands each value twice whatever the flag says; and TestCollectionViewForEachTakesItsOrigins: no Set forEach visit |
