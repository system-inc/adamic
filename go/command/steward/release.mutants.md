# Release mutants

A release's number is the seed's, 4364, plus the first-parent commits on main after the seed's commit, c34bd30b46, both
named in go/release/series (release.go's releaseNumber, #wje5nss), read from git alone so a run again at the same commit
gets the same number and two merges never share one. The tests answer releaseNumber's git from a stand-in that holds
each question it may ask.

The unscoped adamic is a shim this steward stages beside steward-go's packages (release.go's releaseShimFiles,
#ysw65t2): its one dependency is @system-inc/adamic at the release's exact version, the npm stage publishes it only as
the package stage staged it, and it publishes after the dispatcher.

npm-served (npm_served.go) waits until npm serves a package at a version, which the release workflow's npm job runs
after each publish: a package is served only once both of its documents hold the version.

| Mutant                      | Edit                                                                                                | Patch                                                                           | Red                                                 | Run                                                                                                                                     |
| --------------------------- | --------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- | --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| count-whole-history         | The count is taken over HEAD's whole first-parent history rather than after the seed.               | `go/command/steward/testdata/release-mutants/count-whole-history.patch`         | `TestReleaseNumberIsTheSeedPlusTheMergesAfterIt`    | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestReleaseNumberIsTheSeedPlusTheMergesAfterIt$' ./go/command/steward/`    |
| seed-never-checked          | The seed's place on HEAD's first-parent line is never checked, so another line's count is numbered. | `go/command/steward/testdata/release-mutants/seed-never-checked.patch`          | `TestReleaseNumberRefusesWhatWouldCountWrong`       | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestReleaseNumberRefusesWhatWouldCountWrong$' ./go/command/steward/`       |
| shim-dependency-a-range     | The shim depends on the dispatcher by a range rather than the release's version.                    | `go/command/steward/testdata/release-mutants/shim-dependency-a-range.patch`     | `TestReleaseShimDependsOnTheDispatcherAtItsVersion` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestReleaseShimDependsOnTheDispatcherAtItsVersion$' ./go/command/steward/` |
| shim-bytes-never-compared   | The staged shim's files are never compared with what the release stages.                            | `go/command/steward/testdata/release-mutants/shim-bytes-never-compared.patch`   | `TestStagedShimIsHeldToWhatTheReleaseStages`        | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestStagedShimIsHeldToWhatTheReleaseStages$' ./go/command/steward/`        |
| shim-before-dispatcher      | The shim publishes before the dispatcher it depends on.                                             | `go/command/steward/testdata/release-mutants/shim-before-dispatcher.patch`      | `TestReleasePublishesTheShimLast`                   | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestReleasePublishesTheShimLast$' ./go/command/steward/`                   |
| install-document-never-read | npm-served reads a package's full document alone, never the one an install reads.                   | `go/command/steward/testdata/release-mutants/install-document-never-read.patch` | `TestNpmServedWaitsForBothDocuments`                | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestNpmServedWaitsForBothDocuments$' ./go/command/steward/`                |
