# Self-capture mutants

A local function value that captures the variable its own initializer declares gets that variable's storage and a
readiness cell before the initializer runs, as a switch binding has (touch and variables, locals.go, #dv99xzy). The pin
holds eight programs to Node on both backends, among them a number read in its dead zone and a switch case's const.

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| A | The stop is put back in touch. Every program stops at its declaration. | `internal/lower/mutants/self-capture/stop-again.patch` | `TestSelfCaptureAgrees` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle && go test -count=1 -run '^TestSelfCaptureAgrees$' ./internal/oracle/` |
| B | The readiness cell starts ready. Number_during_initializer reads total's zero storage and prints 1. | `internal/lower/mutants/self-capture/ready-from-the-start.patch` | `TestSelfCaptureAgrees` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle && go test -count=1 -run '^TestSelfCaptureAgrees$' ./internal/oracle/` |
| C | A switch binding's cell is declared again. Switch_case declares its cell twice and stops. | `internal/lower/mutants/self-capture/switch-cell-again.patch` | `TestSelfCaptureAgrees` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle && go test -count=1 -run '^TestSelfCaptureAgrees$' ./internal/oracle/` |
