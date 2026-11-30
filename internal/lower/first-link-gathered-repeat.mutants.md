# A gathered pass's repeats passed over (#wavembw wall 12 A)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-gathered-repeat.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The key reduced to the site alone | `internal/lower/mutants/first-link-gathered-repeat-key-site-only.patch` | `TestFirstLinkGatheredNewWordsAtARecordedSiteAreRecorded` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkGatheredNewWordsAtARecordedSiteAreRecorded$'` | In firstLinkPass, key a gathered pass's recorded stops by their site alone, without their words. | A new finding at a recorded site is passed over as a repeat: its row is missing and the pass doesn't run again. |
| B. The pass-over removed | `internal/lower/mutants/first-link-gathered-repeat-pass-over-removed.patch` | `TestFirstLinkGatheredRepeatIsPassedOver` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkGatheredRepeatIsPassedOver$'` | In firstLinkPass, take a gathered stop at a site the pass recorded before as every pass's is, a Gap. | The second run's shared stop is a Gap again, which abandons the judgment, and the pass never runs a third time. |
