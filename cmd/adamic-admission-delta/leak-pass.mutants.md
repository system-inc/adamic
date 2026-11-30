# The agreement run's leak pass: mutants

The leak pass (agreement.go's runAgreement worker, leakCheckStopped and leakRunUnsafe) runs each program that agreed and finished once more with `detect_leaks=1` (#anpw271). Each mutant is one edit to agreement.go, a patch here, red at its one test; all four ran red on J-xy7fkac at this head's tree (main 42951dd3).

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| pass-skipped | The leak pass skipped: no program that agreed runs again with detect_leaks=1. | `cmd/adamic-admission-delta/mutants/leak-pass/pass-skipped.patch` | `TestAgreementLeakPassFindsALeak` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestAgreementLeakPassFindsALeak$' ./cmd/adamic-admission-delta/` |
| skip-every-nonzero-exit | The skip set widened to every nonzero exit, so a program that finishes with its own exit code is never asked. | `cmd/adamic-admission-delta/mutants/leak-pass/skip-every-nonzero-exit.patch` | `TestAgreementLeakPassAsksAProgramThatSetsItsOwnExit` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestAgreementLeakPassAsksAProgramThatSetsItsOwnExit$' ./cmd/adamic-admission-delta/` |
| ruled-stops-asked | Ruled stops asked: exit 70 no longer skips, so a stop's leak run is judged. | `cmd/adamic-admission-delta/mutants/leak-pass/ruled-stops-asked.patch` | `TestAgreementLeakPassSkipsAStop` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestAgreementLeakPassSkipsAStop$' ./cmd/adamic-admission-delta/` |
| leak-report-not-judged | A leak report not judged: the leak run is unsafe only by what memoryUnsafe reads, never LeakSanitizer's own report. | `cmd/adamic-admission-delta/mutants/leak-pass/leak-report-not-judged.patch` | `TestAgreementLeakPassFindsALeak` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestAgreementLeakPassFindsALeak$' ./cmd/adamic-admission-delta/` |
