package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/release"
	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// Adamic's release (#ysw65t2, #wje5nss) is go/release/build.sh's four binaries, published once to GitHub and to npm.
// The workflow builds them with build.sh, the one recipe, and this steward does what comes before and after: the plan
// (release-plan, project_commands.go), which says the version and whether anything shipped changed, and the release
// command, whose package stage stages and packs the npm packages from build.sh's output and whose npm stage publishes
// them. The GitHub release sits between the two stages, made by the workflow, so the order is Release's contract: a
// draft, its assets read back from their public addresses, latest, and npm only then.
//
// npm carries the release as @system-inc/adamic, the dispatcher, whose launcher checks the platform's binary against
// the release's SHA256SUMS before it runs it, beside its platform packages @system-inc/adamic-<os>-<cpu>, and as the
// unscoped adamic, a shim with one dependency, @system-inc/adamic at the same version, whose adamic command requires
// the scoped launcher (Kirk's shape, as cohere's dispatcher is scoped). steward-go's release stages the dispatcher and
// the platform packages and nothing beside them, so this steward stages the shim (releaseShimFiles) and publishes it
// last, after the dispatcher it depends on.

// releaseSeriesPath holds the series every version starts with, 0.7, and the release counter's seed.
const releaseSeriesPath = "go/release/series"

// releaseScriptPath is the one recipe that builds a release's binaries, which the workflow runs.
const releaseScriptPath = "go/release/build.sh"

// releaseSeed is where the release counter starts, as go/release/series names it beside the series: a commit on main's
// first-parent line, and the number a release of that commit would take. main's ruleset admits a commit only through
// the merge queue, so every first-parent commit after the seed is one merge, and a release's number is the seed's plus
// how many have landed since. The seed is the merge of pull request #325, main's tip when the counter was cut, at
// Loom's last landed block, 4364: a version took its block's number while Loom landed Adamic's changes (v0.7.4003 is
// the one released), so every number after it is higher than any a block named.
type releaseSeed struct {
	commit string
	number uint64
}

// releaseNumber is the number a release of the checkout's `HEAD` takes: the seed's number plus the first-parent commits
// of `HEAD` after the seed's commit, read from git alone, so a run again at the same commit gets the same number, two
// merges never share one, and it only goes forward, since main is never rewritten. It refuses a shallow checkout, whose
// count would be short, and a `HEAD` whose first-parent history doesn't pass through the seed, whose count would be of
// another line.
func releaseNumber(git release.Git, seed releaseSeed) (uint64, error) {
	shallow, shallowError := releaseGitOutput(git, "rev-parse", "--is-shallow-repository")
	if shallowError != nil {
		return 0, shallowError
	}
	if strings.TrimSpace(shallow) != "false" {
		return 0, errors.New(
			"the checkout is shallow, so it can't count the merges after " + seed.commit +
				": check it out with its whole history",
		)
	}
	line, lineError := releaseGitOutput(git, "rev-list", "--first-parent", "HEAD")
	if lineError != nil {
		return 0, lineError
	}
	if !slices.Contains(strings.Fields(line), seed.commit) {
		return 0, errors.New(
			"HEAD's first-parent history doesn't pass through " + seed.commit +
				", the commit the release counter starts after, so its merges can't be counted",
		)
	}
	counted, countError := releaseGitOutput(git, "rev-list", "--first-parent", "--count", seed.commit+"..HEAD")
	if countError != nil {
		return 0, countError
	}
	merges, parseError := strconv.ParseUint(strings.TrimSpace(counted), 10, 64)
	if parseError != nil {
		return 0, fmt.Errorf("git counted the merges after %s as %q, which isn't a number", seed.commit, counted)
	}
	return seed.number + merges, nil
}

// readReleaseSeries reads go/release/series: lines starting with # say what it holds, the first other line is the
// series, and the second the counter's seed, its 40-hex commit and its number.
func readReleaseSeries(content string) (string, releaseSeed, error) {
	var lines []string
	for line := range strings.Lines(content) {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) != 2 {
		return "", releaseSeed{}, fmt.Errorf(
			"%s holds %d lines that aren't comments, and wants two: the series, then the seed's commit and number",
			releaseSeriesPath, len(lines))
	}
	words := strings.Fields(lines[1])
	if len(words) != 2 || len(words[0]) != 40 || strings.Trim(words[0], "0123456789abcdef") != "" {
		return "", releaseSeed{}, fmt.Errorf("%s's seed line is %q, and wants a 40-hex commit and a number",
			releaseSeriesPath, lines[1])
	}
	number, parseError := strconv.ParseUint(words[1], 10, 64)
	if parseError != nil {
		return "", releaseSeed{}, fmt.Errorf("%s's seed number %q isn't a number", releaseSeriesPath, words[1])
	}
	return lines[0], releaseSeed{commit: words[0], number: number}, nil
}

// releaseGitOutput is what git printed for arguments, or an error naming them when it couldn't run or exited other
// than 0.
func releaseGitOutput(git release.Git, arguments ...string) (string, error) {
	answer, gitError := git("", arguments...)
	if gitError != nil {
		return "", gitError
	}
	if answer.ExitCode != 0 {
		return "", fmt.Errorf(
			"git %s exited %d: %s",
			strings.Join(arguments, " "),
			answer.ExitCode,
			strings.Join(answer.Lines, "; "),
		)
	}
	return answer.Output, nil
}

// releaseTargets are the platforms a release ships, build.sh's four. Adamic's native builds are proven on darwin/arm64
// and both Linux ones (go/compiler/toolchain's triples); darwin/amd64 ships gated on its own binary's --version, run
// natively on an Intel Mac by the release workflow, and Windows follows once go/command/adamic builds for it
// (#0pynmhm).
var releaseTargets = []release.Target{
	{OperatingSystem: "darwin", Architecture: "amd64"},
	{OperatingSystem: "darwin", Architecture: "arm64"},
	{OperatingSystem: "linux", Architecture: "amd64"},
	{OperatingSystem: "linux", Architecture: "arm64"},
}

// releaseLegalFiles ship in every npm package: the two licenses, either at the user's option, and the notices of what
// is ported into the runtime every program Adamic builds carries.
var releaseLegalFiles = []string{"LICENSE-APACHE", "LICENSE-MIT", "THIRD_PARTY_NOTICES.md"}

// releaseDeclarationAt is Adamic's release as the tree at root declares it, with the counter's seed: the series
// go/release/series names, numbered by the counter the runner reads from the seed beside it (releaseNumber); what
// ships, the adamic command with build.sh, the series and the cohere submodule it builds through; build.sh's binaries
// by the names it writes, under dist/binaries, built with go.mod's toolchain; the npm packages, staged under dist/npm;
// and the GitHub repository the release tags are read from.
// It is read when a release command runs, so a tree without a series file fails only that command.
func releaseDeclarationAt(root string) (release.Declaration, releaseSeed, error) {
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(releaseSeriesPath)))
	if readError != nil {
		return release.Declaration{}, releaseSeed{}, fmt.Errorf(
			"%s names the series every version starts with and the counter's seed: %w", releaseSeriesPath, readError)
	}
	series, seed, seriesError := readReleaseSeries(string(content))
	if seriesError != nil {
		return release.Declaration{}, releaseSeed{}, seriesError
	}
	goModule, readError := os.ReadFile(filepath.Join(root, "go.mod"))
	if readError != nil {
		return release.Declaration{}, releaseSeed{}, fmt.Errorf("go.mod names the toolchain a release builds with: %w",
			readError)
	}
	toolchains, toolchainsError := toolchainsOf(goModule)
	if toolchainsError != nil {
		return release.Declaration{}, releaseSeed{}, toolchainsError
	}
	return release.Declaration{
		Versioning: release.Versioning{Series: series, Numbered: release.NumberedByRunner},
		Shipped: []release.Shipped{{
			Name:     "adamic",
			Commands: []string{"go/command/adamic"},
			Paths:    []string{releaseScriptPath, releaseSeriesPath, "libraries/cohere"},
		}},
		Build: release.Build{
			Binary:          "adamic",
			Command:         "./go/command/adamic",
			Targets:         releaseTargets,
			Toolchain:       "go" + toolchains["go"],
			VersionVariable: "main.releaseVersion",
			CommitVariable:  "main.releaseCommit",
			// go/command/adamic's versionLine for a release build.
			VersionLine: func(version string, commit string) string {
				return "adamic " + version + " (" + commit + ")"
			},
			Output: "dist/binaries",
		},
		// The dispatcher is @system-inc/adamic and the platform packages @system-inc/adamic-<os>-<cpu>, as cohere's
		// are. The unscoped adamic is the shim this steward stages beside them (releaseShimFiles).
		Npm: &release.Npm{
			Scope: "@system-inc",
			Name:  "adamic",
			Description: "The Adamic compiler: TypeScript whose types are proven, compiled native through C and " +
				"clang, with no garbage collector.",
			License:          "MIT OR Apache-2.0",
			Author:           "System, Inc.",
			Repository:       "git+https://github.com/system-inc/adamic.git",
			OverrideVariable: "ADAMIC_BINARY",
			Files:            releaseLegalFiles,
			Output:           "dist/npm",
		},
		Page: &release.Page{Repository: "system-inc/adamic"},
	}, seed, nil
}

// The release command's stages, each a job of the workflow's: package stages and packs the npm packages from
// build.sh's binaries, before the GitHub release, and npm publishes what package staged, after it. At the npm stage
// --publish names the one package to publish, so the workflow can wait for npm to serve each and publish again one
// npm dropped (release.yml's npm job).
const (
	releaseFlagStage    = "stage"
	releaseFlagPublish  = "publish"
	releaseStagePackage = "package"
	releaseStageNpm     = "npm"
)

// releaseRun is what one release's steps hand each other.
type releaseRun struct {
	declaration release.Declaration
	stage       string
	publish     string
	version     string
	commit      string
	built       release.Built
	packed      release.Packages
	shim        release.StagedPackage
}

// releaseCommand is `steward release --version <version> [--stage package|npm] [--publish <package>]`, Adamic's
// release composed of the library's steps rather than its whole Command, since build.sh builds the binaries and the
// GitHub release comes between the packages and npm. Version holds the version to the one the counter names at `HEAD`,
// besides the library's own checks; Changed refuses a release of nothing; Packages reads build.sh's binaries under
// dist/binaries, held to their SHA256SUMS, and at the package stage stages and packs the npm packages and the shim, or
// at the npm stage finds the ones package packed, holds them to the same sums and the shim to what it stages; Npm
// publishes at the npm stage alone, the package --publish names or every one in order.
func releaseCommand() *steward.Command {
	run := &releaseRun{}
	return &steward.Command{
		Flags: []steward.Flag{
			{
				Name:       releaseFlagStage,
				TakesValue: true,
				Help: "package, the default, which stages and packs the npm packages from build.sh's binaries, or " +
					"npm, which publishes the packages package staged",
			},
			{
				Name:       releaseFlagPublish,
				TakesValue: true,
				Help: "at the npm stage, the one package to publish, by its npm name; without it the npm stage " +
					"publishes every package, the platforms, then @system-inc/adamic, then the adamic shim",
			},
		},
		Steps: []steward.Step{
			{
				Name:  release.StepVersion,
				Phase: report.PhasePreflight,
				Description: "the stage is package or npm, and the version is the one HEAD's merge counter names, " +
					"higher than every release",
				Run: func(stepContext *steward.Context) error {
					*run = releaseRun{}
					// No stage is the package stage, which publishes nothing, so the flag is never needed to stage a
					// release and publishing is always asked for by name.
					stage, given := stepContext.Flag(releaseFlagStage)
					if !given {
						stage = releaseStagePackage
					}
					if stage != releaseStagePackage && stage != releaseStageNpm {
						return steward.Refuse(fmt.Sprintf(
							"release takes --%s %s or --%s %s, and was given %q",
							releaseFlagStage,
							releaseStagePackage,
							releaseFlagStage,
							releaseStageNpm,
							stage,
						))
					}
					declaration, seed, declarationError := releaseDeclarationAt(stepContext.WorkingDirectory)
					if declarationError != nil {
						return steward.Refuse(declarationError.Error())
					}
					publish, publishGiven := stepContext.Flag(releaseFlagPublish)
					if publishGiven && stage != releaseStageNpm {
						return steward.Refuse(fmt.Sprintf(
							"--%s names a package to publish, and only the %s stage publishes",
							releaseFlagPublish,
							releaseStageNpm,
						))
					}
					if publishGiven && !slices.Contains(releasePackageNames(declaration), publish) {
						return steward.Refuse(fmt.Sprintf(
							"--%s names %q, and the release publishes %s",
							releaseFlagPublish,
							publish,
							strings.Join(releasePackageNames(declaration), ", "),
						))
					}
					version, commit, checkError := release.CheckVersion(stepContext, declaration.Versioning)
					if checkError != nil {
						return checkError
					}
					number, numberError := releaseNumber(release.GitThrough(stepContext), seed)
					if numberError != nil {
						return steward.Refuse(numberError.Error())
					}
					if counted := declaration.Versioning.Version(number); counted != version {
						return steward.Refuse(fmt.Sprintf(
							"HEAD's merge counter names %s, and the release was handed %s, so it isn't this commit's",
							counted,
							version,
						))
					}
					run.declaration, run.stage, run.publish = declaration, stage, publish
					run.version, run.commit = version, commit
					return nil
				},
			},
			{
				Name:        release.StepChanged,
				Phase:       report.PhasePreflight,
				Description: "something the release ships changed since the last release",
				Run: func(stepContext *steward.Context) error {
					return release.CheckChanged(
						stepContext,
						run.declaration.Versioning,
						run.declaration.Shipped,
						run.version,
					)
				},
			},
			{
				Name:  release.StepPackages,
				Phase: report.PhasePackage,
				Description: "build.sh's binaries are the ones their SHA256SUMS names; package stages and packs the " +
					"npm packages and the shim, and npm finds the ones package packed",
				Run: func(stepContext *steward.Context) error {
					built, builtError := builtByScript(stepContext, run.declaration.Build, run.version, run.commit)
					if builtError != nil {
						return builtError
					}
					run.built = built
					npm := *run.declaration.Npm
					if run.stage == releaseStagePackage {
						packed, packError := release.PackNpm(stepContext, npm, run.declaration.Build, built)
						if packError != nil {
							return packError
						}
						run.packed = packed
						shim, shimError := stageShim(stepContext, npm, built.Version)
						run.shim = shim
						return shimError
					}
					packed, stagedError := stagedPackages(stepContext, npm, run.declaration.Build, built)
					if stagedError != nil {
						return stagedError
					}
					run.packed = packed
					shim, shimError := stagedShim(stepContext, npm, built.Version)
					run.shim = shim
					return shimError
				},
			},
			{
				Name:  release.StepNpm,
				Phase: report.PhasePublish,
				Description: "the npm stage publishes with provenance the package --publish names, or every one, the " +
					"platforms first and the shim last",
				Run: func(stepContext *steward.Context) error {
					if run.stage != releaseStageNpm {
						return steward.Skip("this run's stage is " + run.stage + ", which publishes nothing")
					}
					// Each package goes through the library as a release of that package alone, so each is read on
					// npm just before it publishes, and one npm holds already with these bytes is left as it is.
					for _, staged := range releasePublishOrder(run.packed, run.shim, run.publish) {
						if publishError := release.PublishNpm(
							stepContext,
							run.declaration.Page.Repository,
							run.declaration.Versioning,
							release.Packages{Version: run.version, Dispatcher: staged},
							run.commit,
						); publishError != nil {
							return publishError
						}
					}
					return nil
				},
			},
		},
	}
}

// builtByScript is what build.sh made, as the library's packaging reads a build: each target's binary under the
// build's output by the name build.sh gives it, adamic-<os>-<arch>, each held to the SHA256SUMS beside them, and the
// binary this machine can run, when it is one of them, asked for --version, which must name version and commit. A
// binary missing, a sum that differs, or a version line naming another release fails the step, since what would ship
// isn't what the release names.
func builtByScript(
	stepContext *steward.Context,
	build release.Build,
	version string,
	commit string,
) (release.Built, error) {
	directory := filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(build.Output))
	built := release.Built{Version: version, Commit: commit, Output: build.Output}
	var missing []string
	for _, target := range build.Targets {
		name := build.BinaryName(target)
		information, statError := os.Stat(filepath.Join(directory, name))
		if statError != nil || !information.Mode().IsRegular() || information.Mode().Perm()&0o111 == 0 {
			missing = append(missing, name+" isn't an executable file in "+build.Output)
			continue
		}
		built.Binaries = append(built.Binaries, release.BuiltBinary{Target: target, Name: name})
	}
	if len(missing) > 0 {
		return release.Built{}, stepContext.Fail(report.Failure{
			Message: "build.sh's binaries aren't all in " + build.Output + ", so there is no whole release to package",
			Lines:   report.FailureLines(missing),
		})
	}
	sums, readError := os.ReadFile(filepath.Join(directory, release.SumsFileName))
	if readError != nil {
		return release.Built{}, stepContext.Fail(report.Failure{
			Message: build.Output + "/" + release.SumsFileName + ", which build.sh writes, can't be read: " +
				readError.Error(),
		})
	}
	differing, checkError := release.CheckSums(directory, sums)
	if checkError != nil {
		return release.Built{}, checkError
	}
	if len(differing) > 0 {
		return release.Built{}, stepContext.Fail(report.Failure{
			Message: "build.sh's binaries aren't the ones its " + release.SumsFileName + " names",
			Lines:   report.FailureLines(differing),
		})
	}
	host := release.Target{OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	isHost := func(target release.Target) bool { return target.String() == host.String() }
	if slices.ContainsFunc(build.Targets, isHost) {
		if versionError := checkVersionLine(stepContext, build, host, version, commit); versionError != nil {
			return release.Built{}, versionError
		}
	}
	return built, nil
}

// checkVersionLine runs the binary built for host with --version and fails the step unless its first line is the one
// the build names for version and commit, so a binary stamped for another release, or from another commit, never
// packages under this one.
func checkVersionLine(
	stepContext *steward.Context,
	build release.Build,
	host release.Target,
	version string,
	commit string,
) error {
	var answer bytes.Buffer
	result, runError := stepContext.RunTool(steward.Tool{
		Name:           "./" + build.Output + "/" + build.BinaryName(host),
		Arguments:      []string{"--version"},
		StandardOutput: &answer,
	})
	if runError != nil {
		return runError
	}
	first, _, _ := strings.Cut(answer.String(), "\n")
	want := build.VersionLine(version, commit)
	if result.Failed() || first != want {
		return stepContext.Fail(report.Failure{
			Message: build.BinaryName(host) + " --version says " + strconv.Quote(first) + ", and this release is " +
				strconv.Quote(want),
			Lines: result.Lines(),
		})
	}
	// Ignored: the line is for a person reading the log, and the check above already passed.
	_, _ = io.WriteString(stepContext.StandardOutput, build.BinaryName(host)+" says "+first+"\n")
	return nil
}

// stagedPackages are the packages the package stage staged and packed under npm's output, found by the names the
// library stages them under and the tarball names npm packs them as, and held to build.sh's SHA256SUMS as the package
// stage held them (release.CheckPackages), so the npm stage publishes exactly what was staged and proven.
func stagedPackages(
	stepContext *steward.Context,
	npm release.Npm,
	build release.Build,
	built release.Built,
) (release.Packages, error) {
	packages := release.Packages{Version: built.Version}
	var missing []string
	locate := func(name string, directory string) release.StagedPackage {
		staged := release.StagedPackage{
			Name:      name,
			Directory: directory,
			Tarball:   npm.Output + "/" + npmTarballName(name, built.Version),
		}
		if _, statError := os.Stat(
			filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(staged.Tarball)),
		); statError != nil {
			missing = append(missing, staged.Tarball+" isn't there")
		}
		return staged
	}
	for _, binary := range built.Binaries {
		name := npm.PackageName(binary.Target)
		packages.Platforms = append(
			packages.Platforms,
			locate(name, npm.Output+"/"+strings.TrimPrefix(name, npm.Scope+"/")),
		)
	}
	packages.Dispatcher = locate(npm.DispatcherName(), npm.Output+"/"+npm.Name)
	if len(missing) > 0 {
		return release.Packages{}, stepContext.Fail(report.Failure{
			Message: "the package stage's tarballs aren't all in " + npm.Output +
				", so there is nothing whole to publish",
			Lines: report.FailureLines(missing),
		})
	}
	differing, checkError := release.CheckPackages(stepContext.WorkingDirectory, npm, build, built, packages)
	if checkError != nil {
		return release.Packages{}, checkError
	}
	if len(differing) > 0 {
		return release.Packages{}, stepContext.Fail(report.Failure{
			Message: "the staged packages aren't build.sh's binaries, so npm would ship other bytes than the release " +
				"names",
			Lines: report.FailureLines(differing),
		})
	}
	return packages, nil
}

// npmTarballName is the file npm pack writes for a package: its name with the scope's @ dropped and its slash made a
// dash, then the version, `system-inc-adamic-linux-x64-0.7.4370.tgz` for a scoped one and `adamic-0.7.4370.tgz` for one
// with none.
func npmTarballName(name string, version string) string {
	return strings.ReplaceAll(strings.TrimPrefix(name, "@"), "/", "-") + "-" + version + ".tgz"
}

// releaseShimName is the shim's npm name, unscoped: the name a person installs by.
const releaseShimName = "adamic"

// releaseShimDirectory is where the shim is staged under npm's output, apart from the dispatcher's directory, which
// the library names for the package without its scope, adamic too.
const releaseShimDirectory = "shim"

// releasePackageNames are the npm packages a release publishes, in the order it publishes them: the platform
// packages, the dispatcher that depends on them, then the shim that depends on the dispatcher.
func releasePackageNames(declaration release.Declaration) []string {
	var names []string
	for _, target := range declaration.Build.Targets {
		names = append(names, declaration.Npm.PackageName(target))
	}
	return append(names, declaration.Npm.DispatcherName(), releaseShimName)
}

// releasePublishOrder is what the npm stage publishes: the package named alone, or with no name every package, the
// platforms first, then the dispatcher, then the shim, so no package publishes before one it depends on.
func releasePublishOrder(
	packed release.Packages,
	shim release.StagedPackage,
	name string,
) []release.StagedPackage {
	order := append(slices.Clone(packed.Platforms), packed.Dispatcher, shim)
	if name == "" {
		return order
	}
	return slices.DeleteFunc(order, func(staged release.StagedPackage) bool { return staged.Name != name })
}

// releaseShimFile is one file of the staged shim: its path inside the package, its bytes and its mode.
type releaseShimFile struct {
	path    string
	content []byte
	mode    os.FileMode
}

// releaseShimFiles are the shim's files for version: a manifest whose one dependency is the dispatcher at exactly
// version, an adamic command that requires the dispatcher's launcher, and the legal files every package carries, read
// from the tree at root. The launcher reads the process's own arguments and replaces the process with the binary, so
// requiring it is running it, and it resolves the platform package from where the dispatcher is installed.
func releaseShimFiles(root string, npm release.Npm, version string) ([]releaseShimFile, error) {
	manifest, marshalError := json.MarshalIndent(map[string]any{
		"name":        releaseShimName,
		"version":     version,
		"description": npm.Description,
		"license":     npm.License,
		"author":      npm.Author,
		"repository":  map[string]string{"type": "git", "url": npm.Repository},
		"bin":         map[string]string{releaseShimName: "bin/" + releaseShimName},
		"files":       append([]string{"bin/"}, npm.Files...),
		// Pinned exactly, as the dispatcher pins its platform packages: the shim and the dispatcher are one release,
		// and a resolver free to pick another version would pair them across releases.
		"dependencies": map[string]string{npm.DispatcherName(): version},
	}, "", "  ")
	if marshalError != nil {
		return nil, fmt.Errorf("writing the shim's manifest: %w", marshalError)
	}
	command := "#!/usr/bin/env node\n'use strict';\n\n" +
		"// adamic is the name Adamic installs by. The release is " + npm.DispatcherName() + ", which this package\n" +
		"// depends on at its own version, and whose launcher finds this platform's binary, checks it against the\n" +
		"// release's SHA256SUMS, and hands it this process.\n" +
		"require('" + npm.DispatcherName() + "/bin/" + npm.Name + "');\n"
	files := []releaseShimFile{
		{path: "package.json", content: append(manifest, '\n'), mode: 0o644},
		{path: "bin/" + releaseShimName, content: []byte(command), mode: 0o755},
	}
	for _, legal := range npm.Files {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(legal)))
		if readError != nil {
			return nil, fmt.Errorf("the shim carries %s, which can't be read: %w", legal, readError)
		}
		files = append(files, releaseShimFile{path: legal, content: content, mode: 0o644})
	}
	return files, nil
}

// stageShim stages the shim for version under npm's output, packs it there with npm beside the other packages, and
// keeps its tarball as an artifact, as the library keeps theirs.
func stageShim(stepContext *steward.Context, npm release.Npm, version string) (release.StagedPackage, error) {
	files, filesError := releaseShimFiles(stepContext.WorkingDirectory, npm, version)
	if filesError != nil {
		return release.StagedPackage{}, filesError
	}
	directory := npm.Output + "/" + releaseShimDirectory
	for _, file := range files {
		path := filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(directory+"/"+file.path))
		if makeError := os.MkdirAll(filepath.Dir(path), 0o755); makeError != nil {
			return release.StagedPackage{}, makeError
		}
		if writeError := os.WriteFile(path, file.content, file.mode); writeError != nil {
			return release.StagedPackage{}, writeError
		}
		// WriteFile leaves an existing file's mode, and the umask trims a new one's, so the mode is set outright.
		if modeError := os.Chmod(path, file.mode); modeError != nil {
			return release.StagedPackage{}, modeError
		}
	}
	var answer bytes.Buffer
	result, runError := stepContext.RunTool(steward.Tool{
		Name:           "npm",
		Arguments:      []string{"pack", "./" + directory, "--pack-destination", "./" + npm.Output, "--json"},
		StandardOutput: &answer,
	})
	if runError != nil {
		return release.StagedPackage{}, runError
	}
	var packed []struct {
		Filename string `json:"filename"`
	}
	want := npmTarballName(releaseShimName, version)
	if result.Failed() || json.Unmarshal(answer.Bytes(), &packed) != nil || len(packed) != 1 ||
		packed[0].Filename != want {
		return release.StagedPackage{}, stepContext.Fail(report.Failure{
			Message: "npm pack didn't pack the shim as " + want,
			Lines:   result.Lines(),
		})
	}
	tarball := npm.Output + "/" + want
	if keepError := stepContext.KeepArtifact(want, tarball); keepError != nil {
		return release.StagedPackage{}, keepError
	}
	return release.StagedPackage{Name: releaseShimName, Directory: directory, Tarball: tarball}, nil
}

// stagedShim is the shim the package stage staged and packed, found where stageShim puts it and held to the files it
// stages for this version, so the npm stage never publishes a shim that depends on another dispatcher than this
// release's or runs another command.
func stagedShim(stepContext *steward.Context, npm release.Npm, version string) (release.StagedPackage, error) {
	files, filesError := releaseShimFiles(stepContext.WorkingDirectory, npm, version)
	if filesError != nil {
		return release.StagedPackage{}, filesError
	}
	staged := release.StagedPackage{
		Name:      releaseShimName,
		Directory: npm.Output + "/" + releaseShimDirectory,
		Tarball:   npm.Output + "/" + npmTarballName(releaseShimName, version),
	}
	differing := releaseShimDiffers(stepContext.WorkingDirectory, staged, files)
	if _, statError := os.Stat(
		filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(staged.Tarball)),
	); statError != nil {
		differing = append(differing, staged.Tarball+" isn't there")
	}
	if len(differing) > 0 {
		return release.StagedPackage{}, stepContext.Fail(report.Failure{
			Message: "the staged shim isn't the one this release stages, so npm would ship another adamic",
			Lines:   report.FailureLines(differing),
		})
	}
	return staged, nil
}

// releaseShimDiffers says, a line each, how the shim staged in staged.Directory under root differs from files: a file
// missing, or with other bytes or another mode. It answers nothing when they are the same.
func releaseShimDiffers(root string, staged release.StagedPackage, files []releaseShimFile) []string {
	var differing []string
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(staged.Directory+"/"+file.path))
		content, readError := os.ReadFile(path)
		information, statError := os.Stat(path)
		switch {
		case readError != nil || statError != nil:
			differing = append(differing, staged.Directory+"/"+file.path+" isn't there")
		case !bytes.Equal(content, file.content):
			differing = append(differing, staged.Directory+"/"+file.path+" isn't what this release stages")
		case information.Mode().Perm() != file.mode:
			differing = append(differing, fmt.Sprintf("%s/%s has the mode %v, and is staged with %v",
				staged.Directory, file.path, information.Mode().Perm(), file.mode))
		}
	}
	return differing
}

// releasePlanCommand is `steward release-plan`: the version a release of `HEAD` would publish and whether it should,
// asked by the workflow before anything builds, since publishing can't be taken back. It prints the library's plan,
// `version=<version>` and `release=true` or `release=false`, after saying on standard error what it compared, with the
// number the merge counter names at `HEAD` (releaseNumber). It exits 0 with an answer, 1 when it can't answer, since a
// plan that can't answer must never read as nothing to release, and 2 for arguments, which it takes none of.
const releasePlanCommand = "release-plan"

// runReleasePlan answers release-plan in the checkout at the environment's working directory, through git.
func runReleasePlan(arguments []string, environment steward.Environment) int {
	if len(arguments) > 0 {
		// Ignored: exit 2 already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward %s: refused: it takes no arguments, and was given %s\n",
			releasePlanCommand, strings.Join(arguments, " "))
		return refusedExitCode
	}
	return releasePlan(environment.WorkingDirectory, release.GitIn(environment.WorkingDirectory),
		environment.StandardOutput, environment.StandardError)
}

// releasePlan is release-plan's answer for the tree at root, read through git.
func releasePlan(root string, git release.Git, output io.Writer, diagnostic io.Writer) int {
	declaration, seed, declarationError := releaseDeclarationAt(root)
	if declarationError != nil {
		// Ignored: exit 1 already reports that there is no answer, and diagnostic is the only place left to say why.
		fmt.Fprintf(diagnostic, "release-plan can't answer: %v\n", declarationError)
		return 1
	}
	number, numberError := releaseNumber(git, seed)
	if numberError != nil {
		// Ignored: exit 1 already reports that there is no answer, and diagnostic is the only place left to say why.
		fmt.Fprintf(diagnostic, "release-plan can't answer: %v\n", numberError)
		return 1
	}
	// Ignored: the line is for a person reading the log, and the plan below answers either way.
	fmt.Fprintf(diagnostic, "HEAD is %d merges after %s, so its number is %d\n", number-seed.number, seed.commit,
		number)
	return release.PlanCommand([]string{"--number", strconv.FormatUint(number, 10)}, declaration, git, output,
		diagnostic)
}
