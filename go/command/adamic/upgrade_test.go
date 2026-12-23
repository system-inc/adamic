package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Every upgrade test asks for linux amd64. The stand-in release is a shell script, so the asset's name is all the
// platform changes, and the tests read the same on every host.
const (
	upgradeOperatingSystem = "linux"
	upgradeArchitecture    = "amd64"
	upgradeAsset           = "adamic-linux-amd64"
)

// An upgrade from 0.7.1 to 0.7.2 installs 0.7.2 beside 0.7.1 in install.sh's layout and moves the link, leaving no
// temporary file in the root or the link's directory, and a missing link is made. Mutants: the temporary file copied
// rather than renamed, or the link's temporary name never renamed over it, and the root or the link directory holds
// one; the link left where it was, and it still names 0.7.1; the old version removed, and 0.7.1 is gone; the chmod
// dropped, and the version check can't run the binary, so it exits 1.
func TestUpgradeInstallsBesideTheOldAndMovesTheLink(test *testing.T) {
	test.Parallel()
	release := releaseScript("0.7.2", "")
	releases := serveReleases(test, "v0.7.2", map[string][]byte{
		"/releases/download/v0.7.2/" + upgradeAsset: release,
		"/releases/download/v0.7.2/SHA256SUMS":      releaseSums(upgradeAsset, release),
	})
	for _, linked := range []bool{true, false} {
		settings, previous := installedRelease(test, releases)
		link := filepath.Join(settings.linkDirectory, "adamic")
		if !linked {
			if removeError := os.Remove(link); removeError != nil {
				test.Fatal(removeError)
			}
		}
		installed := filepath.Join(settings.root, "0.7.2", "adamic")
		code, output, diagnostic := runUpgrade(settings)
		want := "installed adamic 0.7.2 at " + installed + "\n" + link + " -> " + installed + "\n"
		if code != 0 || output != want || diagnostic != "" {
			test.Fatalf(
				"linked %v: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
				linked,
				code,
				output,
				diagnostic,
				want,
			)
		}
		if got, readError := os.ReadFile(installed); readError != nil || !bytes.Equal(got, release) {
			test.Errorf("linked %v: %s holds %q (%v), want the release's bytes", linked, installed, got, readError)
		}
		if information, statError := os.Stat(installed); statError != nil || information.Mode().Perm() != 0o755 {
			test.Errorf("linked %v: %s is %v (%v), want mode 0755", linked, installed, information, statError)
		}
		if got := linkTarget(test, link); got != installed {
			test.Errorf("linked %v: %s names %s, want %s", linked, link, got, installed)
		}
		if got, readError := os.ReadFile(previous); readError != nil || !bytes.Equal(got, releaseScript("0.7.1", "")) {
			test.Errorf(
				"linked %v: 0.7.1 at %s is %q (%v), want it kept for a rollback",
				linked,
				previous,
				got,
				readError,
			)
		}
		assertNames(test, settings.root, "0.7.1", "0.7.2")
		assertNames(test, filepath.Join(settings.root, "0.7.2"), "adamic")
		assertNames(test, settings.linkDirectory, "adamic")
	}
}

// A build at the latest release says so and changes nothing, and versions compare as numbers, so 0.7.10 is newer than
// 0.7.9 and stays. No file is served, so an upgrade attempted would exit 1 on its download. Mutants: the equality
// check dropped, and 0.7.1 downloads; the versions compared as strings, and 0.7.10 reads older than 0.7.9 and
// downloads; either way nothing may be created under the test's directory.
func TestUpgradeAtTheLatestChangesNothing(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		version, latest, want string
	}{
		{"0.7.1", "v0.7.1", "adamic 0.7.1 is the latest\n"},
		{"0.7.10", "v0.7.9", "adamic 0.7.10 is newer than the latest release, 0.7.9, so nothing changed\n"},
	} {
		directory := test.TempDir()
		settings := upgradeSettings{
			releases:        serveReleases(test, testCase.latest, nil),
			root:            filepath.Join(directory, "share", "adamic"),
			linkDirectory:   filepath.Join(directory, "bin"),
			version:         testCase.version,
			operatingSystem: upgradeOperatingSystem,
			architecture:    upgradeArchitecture,
		}
		code, output, diagnostic := runUpgrade(settings)
		if code != 0 || output != testCase.want || diagnostic != "" {
			test.Errorf(
				"%s against %s: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
				testCase.version,
				testCase.latest,
				code,
				output,
				diagnostic,
				testCase.want,
			)
		}
		assertNames(test, directory)
	}
}

// A download whose sha256 isn't its SHA256SUMS line, or that has no line, is refused before anything else is done
// with it: it is never run, nothing is added to the root, and the link still names 0.7.1. The stand-in touches a
// marker as it runs, so a run before the check shows. Mutants: the sha256 check removed, and the mismatch installs
// 0.7.2 and moves the link; the missing line read as an empty sum, and the refusal names a mismatch, not the missing
// line; the binary run for its version before the check, and the marker is there; the link moved before the check,
// and it names a file that isn't installed.
func TestUpgradeRefusesADownloadItCannotCheck(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name string
		sums func(release []byte) []byte
		want string
	}{
		{
			"mismatch",
			func([]byte) []byte { return releaseSums(upgradeAsset, []byte("another binary\n")) },
			"sha256 mismatch for " + upgradeAsset,
		},
		{
			"no line",
			func(release []byte) []byte { return releaseSums("adamic-darwin-arm64", release) },
			"SHA256SUMS has no line for " + upgradeAsset,
		},
	} {
		marker := filepath.Join(test.TempDir(), "ran")
		release := releaseScript("0.7.2", marker)
		settings, previous := installedRelease(test, serveReleases(test, "v0.7.2", map[string][]byte{
			"/releases/download/v0.7.2/" + upgradeAsset: release,
			"/releases/download/v0.7.2/SHA256SUMS":      testCase.sums(release),
		}))
		code, output, diagnostic := runUpgrade(settings)
		if code != 1 ||
			output != "" ||
			!strings.Contains(diagnostic, testCase.want) ||
			!strings.Contains(diagnostic, "nothing was installed") {
			test.Errorf(
				"%s: got exit %d, stdout %q, stderr %q; want exit 1 and stderr naming %q",
				testCase.name,
				code,
				output,
				diagnostic,
				testCase.want,
			)
		}
		if _, statError := os.Stat(marker); statError == nil {
			test.Errorf("%s: the unchecked download was run", testCase.name)
		}
		assertUnchanged(test, settings, previous)
	}
}

// A checked download whose --version names another version is refused, and nothing is installed or linked. Mutant:
// the version check dropped, and 0.7.2's directory holds a binary that says it is 0.7.3, linked.
func TestUpgradeRefusesABinaryReportingAnotherVersion(test *testing.T) {
	test.Parallel()
	release := releaseScript("0.7.3", "")
	settings, previous := installedRelease(test, serveReleases(test, "v0.7.2", map[string][]byte{
		"/releases/download/v0.7.2/" + upgradeAsset: release,
		"/releases/download/v0.7.2/SHA256SUMS":      releaseSums(upgradeAsset, release),
	}))
	code, output, diagnostic := runUpgrade(settings)
	want := `release v0.7.2's ` + upgradeAsset + ` says it is "0.7.3"; nothing was installed`
	if code != 1 || output != "" || !strings.Contains(diagnostic, want) {
		test.Errorf(
			"got exit %d, stdout %q, stderr %q; want exit 1 and stderr naming %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
	assertUnchanged(test, settings, previous)
}

// An asset the release doesn't have, a 404, is an error naming its address and the status, and its temporary file is
// removed. Mutants: the temporary file kept on a failure, and the root holds it; the status unchecked, and the 404's
// body is saved and refused as a sha256 mismatch, which doesn't name the 404.
func TestUpgradeRefusesAMissingAsset(test *testing.T) {
	test.Parallel()
	settings, previous := installedRelease(test, serveReleases(test, "v0.7.2", map[string][]byte{
		"/releases/download/v0.7.2/SHA256SUMS": releaseSums(upgradeAsset, releaseScript("0.7.2", "")),
	}))
	code, output, diagnostic := runUpgrade(settings)
	want := settings.releases + "/download/v0.7.2/" + upgradeAsset + " answered 404 Not Found"
	if code != 1 || output != "" || !strings.Contains(diagnostic, want) {
		test.Errorf(
			"got exit %d, stdout %q, stderr %q; want exit 1 and stderr naming %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
	assertUnchanged(test, settings, previous)
}

// Where latest redirects to something that isn't a release tag, it is refused by name and nothing is created.
// Mutant: the tag's shape unchecked, and the refusal names a version cut from the segment, not the segment.
func TestUpgradeRefusesALatestThatIsNoReleaseTag(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	settings := upgradeSettings{
		releases:        serveReleases(test, "nightly", nil),
		root:            filepath.Join(directory, "share", "adamic"),
		linkDirectory:   filepath.Join(directory, "bin"),
		version:         "0.7.1",
		operatingSystem: upgradeOperatingSystem,
		architecture:    upgradeArchitecture,
	}
	code, output, diagnostic := runUpgrade(settings)
	want := `whose last segment "nightly" isn't a release tag`
	if code != 1 || output != "" || !strings.Contains(diagnostic, want) {
		test.Errorf(
			"got exit %d, stdout %q, stderr %q; want exit 1 and stderr naming %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
	assertNames(test, directory)
}

// A dev build has no release to compare, so it refuses in one line naming npm install -g @system-inc/adamic, before any
// request. The test binary is a dev build, so the command says the same through run. Mutants: the dev-build refusal
// dropped, and the empty version is refused as a version that isn't one, or a request reaches the server; run's upgrade
// case dropped, and the command prints the usage and exits 2.
func TestUpgradeRefusesADevelopmentBuild(test *testing.T) {
	test.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		test.Errorf("a dev build's upgrade asked for %s", request.URL)
		http.NotFound(writer, request)
	}))
	test.Cleanup(server.Close)
	directory := test.TempDir()
	settings := upgradeSettings{
		releases:        server.URL + "/releases",
		root:            filepath.Join(directory, "share", "adamic"),
		linkDirectory:   filepath.Join(directory, "bin"),
		version:         "",
		operatingSystem: upgradeOperatingSystem,
		architecture:    upgradeArchitecture,
	}
	want := "adamic: upgrade: " + developmentBuildRefusal + "\n"
	code, output, diagnostic := runUpgrade(settings)
	if code != 1 || output != "" || diagnostic != want {
		test.Errorf("got exit %d, stdout %q, stderr %q; want exit 1 and stderr %q", code, output, diagnostic, want)
	}
	assertNames(test, directory)
	if !strings.Contains(developmentBuildRefusal, "npm install -g @system-inc/adamic") {
		test.Errorf("the dev-build refusal doesn't name the fix, npm install -g @system-inc/adamic: %q",
			developmentBuildRefusal)
	}
	// A release-stamped test binary would compare with the real latest through the command, so only a dev one runs it.
	if releaseVersion == "" {
		code, output, diagnostic := runGuardCommand(test, []string{"upgrade"})
		if code != 1 || output != "" || diagnostic != want {
			test.Errorf(
				"adamic upgrade: got exit %d, stdout %q, stderr %q; want exit 1 and stderr %q",
				code,
				output,
				diagnostic,
				want,
			)
		}
	}
}

// An adamic npm installed runs from a platform package's bin under node_modules, and npm keeps it: upgrade refuses it
// in one line naming where it runs from and the npm command that upgrades it, before any request, and changes nothing.
// Mutant: the npm refusal dropped (red: the upgrade asks the server for latest and installs beside the npm one).
func TestUpgradeRefusesAnAdamicNpmInstalled(test *testing.T) {
	test.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		test.Errorf("an npm install's upgrade asked for %s", request.URL)
		http.NotFound(writer, request)
	}))
	test.Cleanup(server.Close)
	directory := test.TempDir()
	executable := filepath.Join(directory, "lib", "node_modules", "@system-inc", "adamic-linux-x64", "bin", "adamic")
	settings := upgradeSettings{
		releases:        server.URL + "/releases",
		root:            filepath.Join(directory, "share", "adamic"),
		linkDirectory:   filepath.Join(directory, "bin"),
		version:         "0.7.1",
		operatingSystem: upgradeOperatingSystem,
		architecture:    upgradeArchitecture,
		executable:      executable,
	}
	want := "adamic: upgrade: " + fmt.Sprintf(npmInstallRefusal, executable) + "\n"
	code, output, diagnostic := runUpgrade(settings)
	if code != 1 || output != "" || diagnostic != want {
		test.Errorf("got exit %d, stdout %q, stderr %q; want exit 1 and stderr %q", code, output, diagnostic, want)
	}
	if !strings.Contains(diagnostic, "npm install -g @system-inc/adamic@latest") {
		test.Errorf("the refusal doesn't name the npm command that upgrades it: %q", diagnostic)
	}
	assertNames(test, directory)
}

// An adamic installed from a release, by curl or install.sh, runs from outside any node_modules and still upgrades,
// so the npm refusal reads where the binary runs from and not that it is a release build. Mutant: the refusal made
// for every release build (red: this upgrade is refused).
func TestUpgradeStillUpgradesAnAdamicAReleaseInstalled(test *testing.T) {
	test.Parallel()
	release := releaseScript("0.7.2", "")
	releases := serveReleases(test, "v0.7.2", map[string][]byte{
		"/releases/download/v0.7.2/" + upgradeAsset: release,
		"/releases/download/v0.7.2/SHA256SUMS":      releaseSums(upgradeAsset, release),
	})
	settings, previous := installedRelease(test, releases)
	settings.executable = previous
	installed := filepath.Join(settings.root, "0.7.2", "adamic")
	code, output, diagnostic := runUpgrade(settings)
	link := filepath.Join(settings.linkDirectory, "adamic")
	want := "installed adamic 0.7.2 at " + installed + "\n" + link + " -> " + installed + "\n"
	if code != 0 || output != want || diagnostic != "" {
		test.Errorf("got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, output, diagnostic, want)
	}
}

// installedByNpm reads a node_modules directory anywhere on the path, as npm, pnpm's store and bun's global lay
// them, and nothing that only reads like one.
func TestInstalledByNpmReadsANodeModulesDirectory(test *testing.T) {
	test.Parallel()
	// Not a machine path: each is a path's text, read by installedByNpm alone, and none is opened.
	for executable, want := range map[string]bool{
		"/usr/local/lib/node_modules/@system-inc/adamic-linux-x64/bin/adamic":                                 true,
		"/project/node_modules/.pnpm/@system-inc+adamic-darwin-arm64@0.7.4370/node_modules/@system-inc/a/bin": true,
		"/home/user/.bun/install/global/node_modules/@system-inc/adamic-linux-arm64/bin/adamic":               true,
		"/home/user/.local/share/adamic/0.7.4370/adamic":                                                      false,
		"/home/user/node_modules_backup/adamic":                                                               false,
		"":                                                                                                    false,
	} {
		if got := installedByNpm(executable); got != want {
			test.Errorf("installedByNpm(%q) = %v, want %v", executable, got, want)
		}
	}
}

// A platform no release carries an asset for is refused by name, before any request. Mutant: the asset check dropped,
// and the upgrade asks the server for latest.
func TestUpgradeRefusesAPlatformWithNoRelease(test *testing.T) {
	test.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		test.Errorf("an upgrade on a platform with no release asked for %s", request.URL)
		http.NotFound(writer, request)
	}))
	test.Cleanup(server.Close)
	directory := test.TempDir()
	settings := upgradeSettings{
		releases:        server.URL + "/releases",
		root:            filepath.Join(directory, "share", "adamic"),
		linkDirectory:   filepath.Join(directory, "bin"),
		version:         "0.7.1",
		operatingSystem: "windows",
		architecture:    "amd64",
	}
	code, output, diagnostic := runUpgrade(settings)
	want := "there is no release for windows amd64"
	if code != 1 || output != "" || !strings.Contains(diagnostic, want) {
		test.Errorf(
			"got exit %d, stdout %q, stderr %q; want exit 1 and stderr naming %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
	assertNames(test, directory)
}

// A file at the link's place is someone's, so the upgrade refuses rather than replace it, and installs nothing.
// Mutants: linkReplaceable passing anything, and the link's rename replaces the file; its call before the download
// dropped, so only the move asks, and 0.7.2 is installed in the root before the refusal.
func TestUpgradeRefusesToReplaceAFileAtTheLink(test *testing.T) {
	test.Parallel()
	release := releaseScript("0.7.2", "")
	settings, _ := installedRelease(test, serveReleases(test, "v0.7.2", map[string][]byte{
		"/releases/download/v0.7.2/" + upgradeAsset: release,
		"/releases/download/v0.7.2/SHA256SUMS":      releaseSums(upgradeAsset, release),
	}))
	link := filepath.Join(settings.linkDirectory, "adamic")
	if removeError := os.Remove(link); removeError != nil {
		test.Fatal(removeError)
	}
	someone := []byte("someone's own adamic\n")
	if writeError := os.WriteFile(link, someone, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	code, output, diagnostic := runUpgrade(settings)
	want := link + " is a file, not a link"
	if code != 1 || output != "" || !strings.Contains(diagnostic, want) {
		test.Errorf(
			"got exit %d, stdout %q, stderr %q; want exit 1 and stderr naming %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
	information, statError := os.Lstat(link)
	if statError != nil || !information.Mode().IsRegular() {
		test.Fatalf("%s is %v (%v), want the regular file left there", link, information, statError)
	}
	if got, readError := os.ReadFile(link); readError != nil || !bytes.Equal(got, someone) {
		test.Errorf("%s holds %q (%v), want %q untouched", link, got, readError, someone)
	}
	assertNames(test, settings.root, "0.7.1")
	assertNames(test, settings.linkDirectory, "adamic")
}

// A version directory that already holds this release's binary, as an upgrade stopped short of the link leaves it, is
// kept and linked; one holding anything else is someone's, and is refused and left as it is. Mutant: the existing
// file's check dropped, and the rename replaces the other bytes and links them.
func TestUpgradeKeepsTheSameBinaryAndRefusesAnother(test *testing.T) {
	test.Parallel()
	release := releaseScript("0.7.2", "")
	releases := serveReleases(test, "v0.7.2", map[string][]byte{
		"/releases/download/v0.7.2/" + upgradeAsset: release,
		"/releases/download/v0.7.2/SHA256SUMS":      releaseSums(upgradeAsset, release),
	})
	for _, testCase := range []struct {
		existing []byte
		code     int
	}{
		{release, 0},
		{[]byte("another adamic\n"), 1},
	} {
		settings, previous := installedRelease(test, releases)
		installed := filepath.Join(settings.root, "0.7.2", "adamic")
		if createDirectoryError := os.MkdirAll(filepath.Dir(installed), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := child_guard.WriteProgram(installed, testCase.existing); writeError != nil {
			test.Fatal(writeError)
		}
		code, _, diagnostic := runUpgrade(settings)
		if code != testCase.code {
			test.Errorf(
				"%q already installed: got exit %d, stderr %q; want exit %d",
				testCase.existing,
				code,
				diagnostic,
				testCase.code,
			)
		}
		if got, readError := os.ReadFile(installed); readError != nil || !bytes.Equal(got, testCase.existing) {
			test.Errorf(
				"%q already installed: %s holds %q (%v), want it left as it was",
				testCase.existing,
				installed,
				got,
				readError,
			)
		}
		link := filepath.Join(settings.linkDirectory, "adamic")
		want := previous
		if testCase.code == 0 {
			want = installed
		}
		if got := linkTarget(test, link); got != want {
			test.Errorf("%q already installed: %s names %s, want %s", testCase.existing, link, got, want)
		}
		assertNames(test, settings.root, "0.7.1", "0.7.2")
		assertNames(test, filepath.Dir(installed), "adamic")
		assertNames(test, settings.linkDirectory, "adamic")
	}
}

// upgrade takes one word at most, a version, so a word that isn't one is a usage error naming the form, and two words
// print the usage, both exit 2 through the command and before the dev-build refusal. Mutants: the word's check dropped,
// and latest or 0.7 reaches the dev-build refusal, exit 1; run matching upgrade with two words after it, and the
// first is read as the version; the leading v not dropped, and upgradeWanted refuses v0.7.1.
func TestUpgradeTakesAVersionAtMost(test *testing.T) {
	test.Parallel()
	for _, word := range []string{"latest", "0.7", "0.7.1.2", "vv0.7.1", "extra"} {
		code, output, diagnostic := runGuardCommand(test, []string{"upgrade", word})
		if want := upgradeVersionRefusal(word) + "\n"; code != 2 || output != "" || diagnostic != want {
			test.Errorf(
				"upgrade %s: got exit %d, stdout %q, stderr %q; want exit 2 and stderr %q",
				word,
				code,
				output,
				diagnostic,
				want,
			)
		}
	}
	code, output, diagnostic := runGuardCommand(test, []string{"upgrade", "0.7.1", "extra"})
	if code != 2 || output != "" || diagnostic != usage+"\n" {
		test.Errorf(
			"upgrade 0.7.1 extra: got exit %d, stdout %q, stderr %q; want exit 2 and usage text",
			code,
			output,
			diagnostic,
		)
	}
	for word, want := range map[string]string{"0.7.4123": "0.7.4123", "v0.7.4123": "0.7.4123"} {
		if got, ok := upgradeWanted(word); !ok || got != want {
			test.Errorf("upgradeWanted(%q) = %q, %v; want %q, true", word, got, ok, want)
		}
	}
}

// upgrade <version> installs that release, an older one here, beside the one in use and moves the link to it, which
// is how a mind rolls back, and never asks for latest. Mutants: the version wanted ignored, and latest is asked for,
// which fails the test; the wanted version compared as latest is, so an older one reads as nothing to do and nothing
// is installed; the link left on 0.7.1.
func TestUpgradeInstallsAnExactVersion(test *testing.T) {
	test.Parallel()
	release := releaseScript("0.7.0", "")
	settings, previous := installedRelease(test, serveReleases(test, "", map[string][]byte{
		"/releases/download/v0.7.0/" + upgradeAsset: release,
		"/releases/download/v0.7.0/SHA256SUMS":      releaseSums(upgradeAsset, release),
	}))
	settings.wanted = "0.7.0"
	link := filepath.Join(settings.linkDirectory, "adamic")
	installed := filepath.Join(settings.root, "0.7.0", "adamic")
	code, output, diagnostic := runUpgrade(settings)
	want := "installed adamic 0.7.0 at " + installed + "\n" + link + " -> " + installed + "\n"
	if code != 0 || output != want || diagnostic != "" {
		test.Fatalf("got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, output, diagnostic, want)
	}
	if got, readError := os.ReadFile(installed); readError != nil || !bytes.Equal(got, release) {
		test.Errorf("%s holds %q (%v), want the release's bytes", installed, got, readError)
	}
	if got := linkTarget(test, link); got != installed {
		test.Errorf("%s names %s, want %s", link, got, installed)
	}
	if _, statError := os.Stat(previous); statError != nil {
		test.Errorf("0.7.1 at %s is gone (%v), want it kept", previous, statError)
	}
	assertNames(test, settings.root, "0.7.0", "0.7.1")
	assertNames(test, settings.linkDirectory, "adamic")
}

// upgrade <version> naming the version in use says so and changes nothing, with no request at all. Mutant: the
// equality check dropped, and the upgrade fetches 0.7.1's files, which the server fails the test for.
func TestUpgradeToTheVersionInUseChangesNothing(test *testing.T) {
	test.Parallel()
	settings, previous := installedRelease(test, serveReleases(test, "", nil))
	wanted, ok := upgradeWanted("v0.7.1")
	if !ok {
		test.Fatal("upgradeWanted refused v0.7.1")
	}
	settings.wanted = wanted
	code, output, diagnostic := runUpgrade(settings)
	if want := "adamic 0.7.1 is the one in use\n"; code != 0 || output != want || diagnostic != "" {
		test.Errorf("got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, output, diagnostic, want)
	}
	assertUnchanged(test, settings, previous)
}

// releaseScript is a stand-in release: a script whose --version's first line is a release's, naming version. A marker
// that isn't empty is a file it makes as it runs, so a test can see whether it was ever run.
func releaseScript(version string, marker string) []byte {
	script := "#!/bin/sh\n"
	if marker != "" {
		script += "touch '" + marker + "'\n"
	}
	return []byte(
		script + "echo 'adamic " + version + " (89c1c7958a9cc358b95fa641a97cca31dd3b718d)'\necho 'go go1.27.1'\n",
	)
}

// releaseSums is a SHA256SUMS of one line, for asset, holding body's sha256.
func releaseSums(asset string, body []byte) []byte {
	return []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(body), asset))
}

// serveReleases serves releases as GitHub does, on loopback: /releases/latest redirects to /releases/tag/<latest>, and
// any other path is the file files holds at it, or 404. An empty latest is a test that must not ask for it, so a
// request for latest fails the test, and with no files as well, any request does. It returns the releases address,
// ADAMIC_RELEASES's form.
func serveReleases(test *testing.T, latest string, files map[string][]byte) string {
	test.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/releases/latest" {
			if latest == "" {
				test.Errorf("asked for %s, which this test never needs", request.URL)
				http.NotFound(writer, request)
				return
			}
			http.Redirect(writer, request, "/releases/tag/"+latest, http.StatusFound)
			return
		}
		body, ok := files[request.URL.Path]
		if !ok {
			if files == nil && latest == "" {
				test.Errorf("asked for %s, and this test downloads nothing", request.URL)
			}
			http.NotFound(writer, request)
			return
		}
		if _, writeError := writer.Write(body); writeError != nil {
			test.Errorf("serving %s: %v", request.URL, writeError)
		}
	}))
	test.Cleanup(server.Close)
	return server.URL + "/releases"
}

// installedRelease lays out what install.sh leaves for 0.7.1 under a directory of the test's own: <root>/0.7.1/adamic,
// and <bin>/adamic linked to it. It returns the settings for an upgrade from 0.7.1 against releases, and where 0.7.1
// is. The upgrade runs the release it downloads, a #!/bin/sh script, so a platform that can't run one skips.
func installedRelease(test *testing.T, releases string) (upgradeSettings, string) {
	test.Helper()
	if runtime.GOOS == "windows" {
		test.Skip("the stand-in release is a #!/bin/sh script, which Windows can't run")
	}
	directory := test.TempDir()
	settings := upgradeSettings{
		releases:        releases,
		root:            filepath.Join(directory, "share", "adamic"),
		linkDirectory:   filepath.Join(directory, "bin"),
		version:         "0.7.1",
		operatingSystem: upgradeOperatingSystem,
		architecture:    upgradeArchitecture,
	}
	previous := filepath.Join(settings.root, "0.7.1", "adamic")
	if createDirectoryError := os.MkdirAll(filepath.Dir(previous), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := child_guard.WriteProgram(previous, releaseScript("0.7.1", "")); writeError != nil {
		test.Fatal(writeError)
	}
	if createDirectoryError := os.MkdirAll(settings.linkDirectory, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if symlinkError := os.Symlink(previous, filepath.Join(settings.linkDirectory, "adamic")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	return settings, previous
}

// assertUnchanged holds a refused upgrade to what installedRelease laid out: 0.7.1 alone in the root, its link alone
// in the link directory, still naming it.
func assertUnchanged(test *testing.T, settings upgradeSettings, previous string) {
	test.Helper()
	assertNames(test, settings.root, "0.7.1")
	assertNames(test, filepath.Dir(previous), "adamic")
	assertNames(test, settings.linkDirectory, "adamic")
	if got := linkTarget(test, filepath.Join(settings.linkDirectory, "adamic")); got != previous {
		test.Errorf("the link names %s, want 0.7.1's %s", got, previous)
	}
}

// assertNames holds a directory to exactly the names given, sorted, so a temporary file left there shows. A directory
// that isn't there holds nothing.
func assertNames(test *testing.T, directory string, want ...string) {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil && !os.IsNotExist(readDirectoryError) {
		test.Fatal(readDirectoryError)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, want) {
		test.Errorf("%s holds %q, want %q", directory, names, want)
	}
}

// linkTarget is what a link names.
func linkTarget(test *testing.T, link string) string {
	test.Helper()
	target, readLinkError := os.Readlink(link)
	if readLinkError != nil {
		test.Fatalf("%s isn't a link: %v", link, readLinkError)
	}
	return target
}

// runUpgrade runs upgrade in this process and returns its exit code, stdout and stderr.
func runUpgrade(settings upgradeSettings) (int, string, string) {
	var output bytes.Buffer
	var diagnostic bytes.Buffer
	code := upgrade(settings, &output, &diagnostic)
	return code, output.String(), diagnostic.String()
}
