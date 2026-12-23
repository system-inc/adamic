# 48-memoize: the plants of its output test

The adapter gives memoize's callback the type it really holds and takes the assertion out of its clearing, and tsc's
JavaScript stays as it was. `test.cjs` holds both edits, the JavaScript and what memoize does to stock's. Each row's
patch changes the adapter to write a different output, so the apply still passes and `test.cjs` reads the mutated
`-after` ref. Verify's Mutants step runs a row by its name,
`adamic/language/adapt/48-memoize/test.mutants.md:<row>`.

Each row makes a scratch of its own first, since one job runs both and each copies the TypeScript source there.

- `callback-kept` also takes out the adapter's own check that the JavaScript is unchanged, which would refuse it first.
- `assertion-kept` writes the same JavaScript, so only the check of the two edits, and the replay, can see it.

| Mutant         | Edit                                                                                         | Patch                                                           | Red                       | Run                                                                                                                                                                                                                                                                                                                                               |
| -------------- | -------------------------------------------------------------------------------------------- | --------------------------------------------------------------- | ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| callback-kept  | Leaves the callback where the clearing was, so each call runs it again                       | `adamic/language/adapt/48-memoize/mutants/callback-kept.patch`  | `TestMemoizeRunsAsStocks` | `LOOM_JOB_SCRATCH=$(mktemp -d) && export LOOM_JOB_SCRATCH && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_typescript_source && tree=$(mktemp -d)/tree && bash adamic/language/apply.sh "$tree" && NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/48-memoize/test.cjs "$tree"` |
| assertion-kept | Leaves the `undefined!` in the clearing, so the slot still claims a function it doesn't hold | `adamic/language/adapt/48-memoize/mutants/assertion-kept.patch` | `TestTwoEditsInPlace`     | `LOOM_JOB_SCRATCH=$(mktemp -d) && export LOOM_JOB_SCRATCH && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_typescript_source && tree=$(mktemp -d)/tree && bash adamic/language/apply.sh "$tree" && NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/48-memoize/test.cjs "$tree"` |
