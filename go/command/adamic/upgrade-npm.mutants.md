# Upgrade's npm refusal mutants

An adamic npm installed runs from a platform package's bin under node_modules, and npm keeps it, so upgrade refuses it
and names `npm install -g @system-inc/adamic@latest` (upgrade.go's installedByNpm, #ysw65t2). An adamic a release
installed, by curl or install.sh, still upgrades.

| Mutant                | Edit                                                                             | Patch                                                               | Red                                                 | Run                                                                                                                                    |
| --------------------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------- | --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| npm-refusal-dropped   | The npm refusal never fires, so an npm install's upgrade asks for latest.        | `go/command/adamic/mutants/upgrade-npm/npm-refusal-dropped.patch`   | `TestUpgradeRefusesAnAdamicNpmInstalled`            | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestUpgradeRefusesAnAdamicNpmInstalled$' ./go/command/adamic/`            |
| every-release-refused | The refusal fires for any adamic whose executable is read, a release's included. | `go/command/adamic/mutants/upgrade-npm/every-release-refused.patch` | `TestUpgradeStillUpgradesAnAdamicAReleaseInstalled` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestUpgradeStillUpgradesAnAdamicAReleaseInstalled$' ./go/command/adamic/` |
