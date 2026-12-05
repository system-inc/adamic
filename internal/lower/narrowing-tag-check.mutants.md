# Narrowing tag check (#ga8cxre)

A narrowing by a literal tag registers no view: narrowedCheckedViews keeps the tag (narrowingTagOf), and expression
tests each read's value for it where it lowers (narrowingTagCheck), as a tag cast tests its operand, stopping a stale
arm with exit 70 before any field of it is read (narrowing_view_origins.go, Adamic's ruling on #ga8cxre).

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/narrowing-tag-check.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant | Patch | Red | Run | Red rows |
| --- | --- | --- | --- | --- |
| The tag test dropped: the read's value is handed on as it lowered, untested, and no view stands in | `internal/lower/mutants/narrowing-tag-test-dropped.patch` | `TestNarrowingTagCheckStopsOrAgrees/upcast_readonly.ts` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestNarrowingTagCheckStopsOrAgrees$'` | Language's p3 and its twins read the stale B's strings as A's numbers |
| The views registered beside the tag, as before the ruling | `internal/lower/mutants/narrowing-tag-view-registered.patch` | `TestNarrowingTagCheckStopsOrAgrees/graphql_shape.ts` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestNarrowingTagCheckStopsOrAgrees$'` | the views make the narrowed arm's arrays demanded again: graphql_shape and type_parameter stop at join, readonly_beside_writable at slice, writable_beside_readonly and upcast_mutable at a checked view of a mutable array field (J-bqcy5yw) |
| A tag cast's view not registered, as a tagged narrowing's isn't | `internal/lower/mutants/narrowing-tag-cast-unviewed.patch` | `TestNarrowingTagCheckStopsOrAgrees/cast_view.ts` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestNarrowingTagCheckStopsOrAgrees$'` | the cast's array is no longer demanded, and its slice lowers |
