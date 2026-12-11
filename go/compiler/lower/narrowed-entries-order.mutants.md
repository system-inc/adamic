# Narrowed entries order (#y16edtx)

narrowedEntries asks typeHolds of every type a local's reads were narrowed to, in order of local and then type id,
before the short-circuit `or` that keeps the local an entry once one holds: typeHolds reaches membersHold only for a type that isn't
the target, so asking in map order, or skipping the rest once one holds, ran membersHold in one run and not the next,
and Loom's executed set for the same program differed between two clean runs (lowering_view_widened.go, Adamic Loom's ruling
on #y16edtx).

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/narrowed-entries-order.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant                                                                                           | Patch                                                            | Red                                               | Run                                                                                                                                                                                                                                                          | Red rows                                                                                                  |
| ------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------- | ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| typeHolds put back behind the short-circuit or: a local's later types are skipped once one holds | `go/compiler/lower/mutants/narrowed-entries-short-circuit.patch` | `TestNarrowedEntriesAsksEveryNarrowedTypeInOrder` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/lower; go test ./go/compiler/lower/ -count=1 -run '^TestNarrowedEntriesAsksEveryNarrowedTypeInOrder$'` | typeHolds is asked of Wide and Other, not Either: local 1's Wide holds first, so its union is never asked |
