# Self-capture mutants

A local function value that captures the variable its own initializer declares gets that variable's storage and a
readiness cell before the initializer runs, as a switch binding has (touch and variables, locals.go, #dv99xzy). The pin
holds nine programs to Node on both backends, among them a number read in its dead zone and a switch case's const,
and a self-capturing var keeps its stop, since a var has no dead zone (Lower's must).

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| A | The stop is put back in touch. Every program stops at its declaration. | `internal/lower/mutants/self-capture/stop-again.patch` | `TestSelfCaptureAgrees` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle && go test -count=1 -run '^TestSelfCaptureAgrees$' ./internal/oracle/` |
| B | The readiness cell starts ready. Number_during_initializer reads total's zero storage and prints 1. | `internal/lower/mutants/self-capture/ready-from-the-start.patch` | `TestSelfCaptureAgrees` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle && go test -count=1 -run '^TestSelfCaptureAgrees$' ./internal/oracle/` |
| C | A switch binding's cell is declared again. Switch_case declares its cell twice and exits otherwise than Node. It also breaks switch_case_declarations/shared.a's counted build, so its run settles internal/native's products alone, never the oracle's counts. | `internal/lower/mutants/self-capture/switch-cell-again.patch` | `TestSelfCaptureAgrees` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/native && go test -count=1 -run '^TestSelfCaptureAgrees$' ./internal/oracle/` |
| D | The block-scoped test is dropped, so a var gets a readiness cell. The var lowers and prints caught and 5 where Node prints NaN. | `internal/lower/mutants/self-capture/var-dead-zone.patch` | `TestSelfCaptureVarStops` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle && go test -count=1 -run '^TestSelfCaptureVarStops$' ./internal/oracle/` |
