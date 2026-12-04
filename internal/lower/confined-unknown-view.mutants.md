# Confined arrays where the viewed set is Unknown (#ga8cxre)

Where checkViewArrays' viewed set is Unknown, an array is still demanded unless every site it reaches is an object
that never leaves the function that made it (view_confined.go, fresh.Confined, Adamic's ruling on #ga8cxre). Such an
object is reachable only through that function's own locals, so no view of a value from outside can hold it, a view
made in the function over anything holding it is a hand-off, and it's viewed only through what the function stores
into it, which the fixpoint marks. A site is asked only where it's the value of a local's Declare or Assign; every
other site may escape, failing closed. While a narrowing view is unresolved, confinement excuses nothing, since that
view gave it no value to read the locals it holds from (Language's must).

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/confined-unknown-view.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant | Patch | Red | Run | Red rows |
| --- | --- | --- | --- | --- |
| The query answers confined always, so a local handed off is never demanded | `internal/lower/mutants/confined-always.patch` | `TestConfinedUnknownViewArrays` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestConfinedUnknownViewArrays$'` | handed to a call, and every other hand-off: the local's slice lowers |
| The push mark dropped from the fixpoint, so a confined local that stores a viewed array is never marked viewed | `internal/lower/mutants/confined-push-mark-dropped.patch` | `TestConfinedUnknownViewArrays` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestConfinedUnknownViewArrays$'` | stores a viewed array: its slice lowers |
| A site that isn't a local's Declare or Assign answered confined | `internal/lower/mutants/confined-unnamed-site.patch` | `TestConfinedUnknownViewArrays` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestConfinedUnknownViewArrays$'` | a literal handed straight to a call: the callee's slice lowers |
| The views not handed to the query, so a view made in the function over what holds a local array is no hand-off, today's bare skip | `internal/lower/mutants/confined-views-ignored.patch` | `TestConfinedSitesTakeViews` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestConfinedSitesTakeViews$'` | inner, held by the viewed box, answered confined |
| Confinement trusted while a narrowing view is unresolved, so the locals that view holds, which it gave no value to read, count as confined | `internal/lower/mutants/confined-unresolved-trusted.patch` | `TestConfinedUnknownViewArrays` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestConfinedUnknownViewArrays$'` | an unresolved narrowing view: the local's slice lowers |
| A narrowing view with reads and no slot counted resolved, so its reads, which give no value, leave confinement trusted | `internal/lower/mutants/confined-slotless-view-resolved.patch` | `TestNarrowingViewWithoutASlotIsUnresolved` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestNarrowingViewWithoutASlotIsUnresolved$'` | the slotless view reads as resolved |
