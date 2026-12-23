# The Node readiness probe's limits: mutants

run_roots gives each root's program one limit and tsc another, much longer one. node_readiness_test.py gives the program
that never ends one second and everything that has to finish five minutes, so a busy machine fails nothing, and it holds
run_roots to asking for that one second (#4ahjgwn). The mutant below hands the program tsc's limit instead, and the test
is red with no load at all. It takes a minute, since the program that never ends runs until that limit.

| Mutant                        | Edit                                                         | Patch                                                                          | Red                       | Run                                                                                                          |
| ----------------------------- | ------------------------------------------------------------ | ------------------------------------------------------------------------------ | ------------------------- | ------------------------------------------------------------------------------------------------------------ |
| program-under-the-build-limit | A root's program runs under tsc's limit in place of its own. | `go/progress/meter/mutants/node_readiness/program-under-the-build-limit.patch` | `TestNodeReadinessPython` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestNodeReadinessPython$' ./go/progress/meter/` |
