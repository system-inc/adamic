# Test-only weak read mutants (#x71hrrs)

A weak field read beside records takes the record's key unheld only when its value is consumed by a test:
truthinessOnly's positions, or `===` and `!==` against a literal `null` or the global `undefined`
(nullishComparisonOnly, internal/lower/method_presence.go). Each row widens one of those positions past the ruling,
and its pin in TestWeakReadTestOnlyKeepsOtherConsumersNotYet, which wants today's NotYet, goes red because the read now
lowers. Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/oracle/records-weak-read-test-only.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.
Written by the f32-build lane and checked to apply there, never run there; the rows' Loom jobs are the record.

| Mutant | Patch | Red | Run | Edit |
|---|---|---|---|---|
| A. A typeof consumer counts as a test | `internal/lower/mutants/weak-read-test-only-typeof.patch` | `TestWeakReadTestOnlyKeepsOtherConsumersNotYet/typeof` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm stage3/api stage3/typescript && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestWeakReadTestOnlyKeepsOtherConsumersNotYet$/^typeof$'` | nullishComparisonOnly answers true when node's parent is a typeof expression, so `typeof r.exports` reads the record's key unheld. |
| B. === against any literal counts as a test | `internal/lower/mutants/weak-read-test-only-any-literal.patch` | `TestWeakReadTestOnlyKeepsOtherConsumersNotYet/number_equality` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm stage3/api stage3/typescript && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestWeakReadTestOnlyKeepsOtherConsumersNotYet$/^number_equality$'` | nullishComparisonOnly answers true for `===` against any literal, so `r.exports === 0` reads the record's key unheld. |
