package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/release"
)

// releaseTestSeed is the seed the tree's go/release/series names: the merge of #325, at Loom's last block, 4364.
var releaseTestSeed = releaseSeed{commit: "c34bd30b4642d0e64c9934465ddd18935b1d79cc", number: 4364}

// The counter starts after its seed's commit at its seed's number and adds one for each first-parent commit after it:
// at the seed itself the number is 4364, seven merges later 4371. Asked again at the same commit it answers the same,
// and the next merge's number is one higher, so two merges never share a version. Mutant: the count taken over `HEAD`'s
// whole first-parent history rather than after the seed (red: the fake git is asked for a count it doesn't answer).
func TestReleaseNumberIsTheSeedPlusTheMergesAfterIt(test *testing.T) {
	test.Parallel()
	numbered := map[uint64]string{}
	for _, example := range []struct {
		merges string
		want   uint64
	}{
		{"0\n", 4364},
		{"7\n", 4371},
		{"8\n", 4372},
	} {
		git := releaseGit(test, releaseLine{
			shallow:      "false\n",
			firstParents: releaseFirstParents(),
			count:        example.merges,
		})
		first, firstError := releaseNumber(git, releaseTestSeed)
		again, againError := releaseNumber(git, releaseTestSeed)
		if firstError != nil || againError != nil {
			test.Fatalf("%s merges: %v, %v", strings.TrimSpace(example.merges), firstError, againError)
		}
		if first != example.want || again != first {
			test.Errorf("%s merges after the seed: numbered %d, then %d, want %d both times",
				strings.TrimSpace(example.merges), first, again, example.want)
		}
		if earlier, taken := numbered[first]; taken {
			test.Errorf("%s merges and %s merges share the number %d", earlier, strings.TrimSpace(example.merges),
				first)
		}
		numbered[first] = strings.TrimSpace(example.merges)
	}
}

// The counter refuses what would count wrong: a shallow checkout, whose count is short; a `HEAD` whose first-parent
// line never passes the seed, whose count would be another line's; a count that isn't a number; and a git that exits
// other than 0. Mutant: the seed's place on the line never checked (red: a line without it is numbered).
func TestReleaseNumberRefusesWhatWouldCountWrong(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name string
		line releaseLine
		says string
	}{
		{"shallow", releaseLine{shallow: "true\n", firstParents: releaseFirstParents(), count: "3\n"}, "shallow"},
		{
			"another line",
			releaseLine{shallow: "false\n", firstParents: "1111111111111111111111111111111111111111\n", count: "3\n"},
			"doesn't pass through " + releaseTestSeed.commit,
		},
		{"no number", releaseLine{shallow: "false\n", firstParents: releaseFirstParents(), count: "three\n"},
			"isn't a number"},
		{"git fails", releaseLine{shallow: "false\n", firstParents: releaseFirstParents(), countExit: 128},
			"exited 128"},
	} {
		number, numberError := releaseNumber(releaseGit(test, example.line), releaseTestSeed)
		if numberError == nil || !strings.Contains(numberError.Error(), example.says) {
			test.Errorf("%s: numbered %d with error %v, want an error saying %q", example.name, number, numberError,
				example.says)
		}
	}
}

// The declaration reads the series and the toolchain from the tree, and names build.sh's binaries as build.sh writes
// them and the npm packages as cohere's are named: adamic-<goos>-<goarch> in dist/binaries, and
// @system-inc/adamic-<os>-<cpu> in npm's spelling, so Go's amd64 is npm's x64. Mutant: a target dropped from
// releaseTargets (red: two names where three are wanted).
func TestReleaseDeclarationNamesBuildScriptsBinaries(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{
		releaseSeriesPath: "# the series, then the seed\n0.7\n" + releaseTestSeed.commit + " 4364\n",
		"go.mod":          "module example.com/project\n\ngo 1.27\n\ntoolchain go1.27.1\n",
	})
	declaration, seed, declarationError := releaseDeclarationAt(root)
	if declarationError != nil {
		test.Fatal(declarationError)
	}
	if seed != releaseTestSeed {
		test.Errorf("the seed is %+v, want %+v", seed, releaseTestSeed)
	}
	if name := declaration.Npm.DispatcherName(); name != "adamic" {
		test.Errorf("the dispatcher publishes as %q, want the unscoped adamic", name)
	}
	if declaration.Versioning.Series != "0.7" || declaration.Versioning.Numbered != release.NumberedByRunner {
		test.Errorf("versioning is %+v, want the series 0.7 numbered by the runner", declaration.Versioning)
	}
	if declaration.Build.Toolchain != "go1.27.1" {
		test.Errorf("the build's toolchain is %q, want go.mod's go1.27.1", declaration.Build.Toolchain)
	}
	var binaries []string
	var packages []string
	for _, target := range declaration.Build.Targets {
		binaries = append(binaries, declaration.Build.BinaryName(target))
		packages = append(packages, declaration.Npm.PackageName(target))
	}
	wantBinaries := []string{"adamic-darwin-arm64", "adamic-linux-amd64", "adamic-linux-arm64"}
	wantPackages := []string{
		"@system-inc/adamic-darwin-arm64",
		"@system-inc/adamic-linux-x64",
		"@system-inc/adamic-linux-arm64",
	}
	if !slices.Equal(binaries, wantBinaries) || !slices.Equal(packages, wantPackages) {
		test.Errorf("the release names binaries %q and packages %q, want %q and %q", binaries, packages,
			wantBinaries, wantPackages)
	}
	commit := "89c1c7958a9cc358b95fa641a97cca31dd3b718d"
	if line := declaration.Build.VersionLine("0.7.4370", commit); line != "adamic 0.7.4370 ("+commit+")" {
		test.Errorf("a release's version line is %q, want go/command/adamic's versionLine", line)
	}
	if declaration.Build.Output != "dist/binaries" || declaration.Npm.Output != "dist/npm" {
		test.Errorf("the binaries are read from %q and the packages staged in %q, want dist/binaries and dist/npm",
			declaration.Build.Output, declaration.Npm.Output)
	}
}

// A tree without the series file has no release to declare, and says which file is missing rather than inventing a
// series.
func TestReleaseDeclarationNeedsTheSeries(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{"go.mod": "module example.com/project\n\ngo 1.27\n"})
	if _, _, declarationError := releaseDeclarationAt(root); declarationError == nil ||
		!strings.Contains(declarationError.Error(), releaseSeriesPath) {
		test.Errorf("a tree without %s declared a release, or didn't name the file: %v", releaseSeriesPath,
			declarationError)
	}
}

// The tree's own build.sh builds exactly the release's targets, and its series file names the series 0.7 and the seed,
// the merge of #325 at 4364, so the binaries the workflow builds are the ones the packages are made from. Mutant: a
// target added to build.sh's loop alone (red: the script builds what the declaration doesn't name).
func TestBuildScriptBuildsTheReleasesTargets(test *testing.T) {
	test.Parallel()
	// Reads: go/release/build.sh
	// Reads: go/release/series
	root, absoluteError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	script, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(releaseScriptPath)))
	if readError != nil {
		test.Fatal(readError)
	}
	var built []string
	for line := range strings.Lines(string(script)) {
		if words, found := strings.CutPrefix(strings.TrimSpace(line), "for target in "); found {
			built = strings.Fields(strings.TrimSuffix(words, "; do"))
		}
	}
	var declared []string
	for _, target := range releaseTargets {
		declared = append(declared, target.String())
	}
	if !slices.Equal(built, declared) {
		test.Errorf("%s builds %q, and the release declares %q", releaseScriptPath, built, declared)
	}
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(releaseSeriesPath)))
	if readError != nil {
		test.Fatal(readError)
	}
	series, seed, seriesError := readReleaseSeries(string(content))
	if seriesError != nil {
		test.Fatal(seriesError)
	}
	if series != "0.7" || seed != releaseTestSeed {
		test.Errorf("%s names the series %q and the seed %+v, want 0.7 and %+v", releaseSeriesPath, series, seed,
			releaseTestSeed)
	}
}

// The series file is the series, then the seed's commit and number, with # lines saying what it holds; any other
// shape is refused naming the file rather than read as some series.
func TestReadReleaseSeriesRefusesAnotherShape(test *testing.T) {
	test.Parallel()
	for content, says := range map[string]string{
		"0.7\n":                                         "wants two",
		"0.7\nc34bd30b 4364\n":                          "40-hex commit",
		"0.7\n" + releaseTestSeed.commit + "\n":         "40-hex commit",
		"0.7\n" + releaseTestSeed.commit + " many\n":    "isn't a number",
		"0.7\n" + releaseTestSeed.commit + " 4364\n1\n": "wants two",
	} {
		if _, _, seriesError := readReleaseSeries(content); seriesError == nil ||
			!strings.Contains(seriesError.Error(), says) {
			test.Errorf("%q read with %v, want an error saying %q", content, seriesError, says)
		}
	}
}

// npm pack drops a scope's @ and makes its slash a dash, so the npm stage finds each tarball the package stage packed
// by its package's name.
func TestNpmTarballNameIsNpmPacks(test *testing.T) {
	test.Parallel()
	for name, want := range map[string]string{
		"@system-inc/adamic-linux-x64": "system-inc-adamic-linux-x64-0.7.4370.tgz",
		"@system-inc/adamic":           "system-inc-adamic-0.7.4370.tgz",
		"adamic":                       "adamic-0.7.4370.tgz",
	} {
		if got := npmTarballName(name, "0.7.4370"); got != want {
			test.Errorf("%s packs as %q, want %q", name, got, want)
		}
	}
}

// releaseLine is what a stand-in git answers about a checkout's history: whether it is shallow, `HEAD`'s first-parent
// commits, a line each, and how many there are after the seed, or the exit code that count fails with.
type releaseLine struct {
	shallow      string
	firstParents string
	count        string
	countExit    int
}

// releaseFirstParents is a first-parent line that passes through the seed: two merges after it, and one before.
func releaseFirstParents() string {
	return "3333333333333333333333333333333333333333\n2222222222222222222222222222222222222222\n" +
		releaseTestSeed.commit + "\n0000000000000000000000000000000000000000\n"
}

// releaseGit is a git that answers releaseNumber's three questions from line, and fails the test on any other, so a
// counter that asks for something else is caught by what it asked.
func releaseGit(test *testing.T, line releaseLine) release.Git {
	return func(_ string, arguments ...string) (release.GitResult, error) {
		switch strings.Join(arguments, " ") {
		case "rev-parse --is-shallow-repository":
			return release.GitResult{Output: line.shallow}, nil
		case "rev-list --first-parent HEAD":
			return release.GitResult{Output: line.firstParents}, nil
		case "rev-list --first-parent --count " + releaseTestSeed.commit + "..HEAD":
			if line.countExit != 0 {
				return release.GitResult{ExitCode: line.countExit, Lines: []string{"fatal: bad revision"}}, nil
			}
			return release.GitResult{Output: line.count}, nil
		}
		test.Errorf("the counter asked git %q, which it has no reason to", arguments)
		return release.GitResult{ExitCode: 128, Lines: []string{"fatal: not asked for"}}, nil
	}
}
