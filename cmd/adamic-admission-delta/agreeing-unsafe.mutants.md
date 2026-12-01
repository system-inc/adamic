# An agreeing run with a sanitizer's report: mutants

The agreement run judges a program memory-unsafe when its comparison run agreed with Node in exit and stdout, all outputsAgree compares, and still shows a sanitizer's report (#fsa1crc). leakCheckStopped never asks such a run, so the judgment in runAgreement is its only read. The mutant drops that read back to disagreements only, as it was before.

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| read-dropped | An agreeing run's sanitizer report is no longer read, so a program that agrees in exit and stdout reads agreeing whatever its stderr shows. | `cmd/adamic-admission-delta/mutants/agreeing-unsafe/read-dropped.patch` | `TestAgreementAgreeingRunWithASanitizersReportIsMemoryUnsafe` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestAgreementAgreeingRunWithASanitizersReportIsMemoryUnsafe$' ./cmd/adamic-admission-delta/` |
