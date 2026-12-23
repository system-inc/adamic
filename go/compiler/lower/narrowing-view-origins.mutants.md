# Narrowing view origins (#ga8cxre)

A view narrowedCheckedViews registers (the narrowed-arm floor and the swing) has no value of its own, so its
ViewOrigins slot holds nil. Its value enters it at each read the view was registered for, so expression adds what
each such read lowers to as an origin of the view (ViewNarrowings), and viewOrigins gives way to those values once
every read has lowered (lowering_narrowing_view_origins.go, Adamic's ruling on #ga8cxre).

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/narrowing-view-origins.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant                                                                                         | Patch                                                           | Red                                          | Run                                                                                                                                                                                                             | Red rows                                                                                           |
| ---------------------------------------------------------------------------------------------- | --------------------------------------------------------------- | -------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| The origin dropped in expression, so no read gives its view a value and none is marked lowered | `go/compiler/lower/mutants/narrowing-view-origin-dropped.patch` | `TestNarrowingViewOriginsResolved`           | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && go test ./go/compiler/lower/ -count=1 -run '^TestNarrowingViewOriginsResolved$'`           | graphql shape and stale arm: their reads unlowered, their views unresolved                         |
| The proof window closes without the narrowing views it held, so a slot outlives its nil        | `go/compiler/lower/mutants/narrowing-view-window-kept.patch`    | `TestNarrowingViewSlotsCloseWithTheirWindow` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && go test ./go/compiler/lower/ -count=1 -run '^TestNarrowingViewSlotsCloseWithTheirWindow$'` | the window's view keeps its slot, and the predicate's nil after it is read as resolved and dropped |
