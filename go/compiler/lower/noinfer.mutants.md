# NoInfer mutants

concrete reads a NoInfer<T> as its T (withoutNoInfer, lowering_instantiate.go), since NoInfer is only an inference
marker with no representation of its own, and inferTypes reads a generic call's binders back through it
(generic.go) (#dwr9t5a). The pin requires tsc's shape, a loop over
readonly NoInfer<S>[], and NoInfer around an array, in a union and in an object's field, to lower and
agree with Node on both backends.

| Mutant | Edit                                                               | Patch                                                   | Red                    | Run                                                                                                                                             |
| ------ | ------------------------------------------------------------------ | ------------------------------------------------------- | ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| A      | withoutNoInfer returns its argument as it is.                      | `go/compiler/lower/mutants/noinfer/drop-unwrap.patch`   | `TestNoInferIsItsType` | `source go/setup/sandboxed-job.sh && sandboxed_products ./go/tests/oracle && go test -count=1 -run '^TestNoInferIsItsType$' ./go/tests/oracle/` |
| B      | inferTypes compares a NoInfer as it is, so total's T stays unread. | `go/compiler/lower/mutants/noinfer/infer-through.patch` | `TestNoInferIsItsType` | `source go/setup/sandboxed-job.sh && sandboxed_products ./go/tests/oracle && go test -count=1 -run '^TestNoInferIsItsType$' ./go/tests/oracle/` |
