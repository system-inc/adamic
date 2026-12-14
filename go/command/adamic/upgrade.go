package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// releasesAddress is where Adamic's releases are published: every landed Loom block is a release tagged
// v0.7.<block>, and GitHub's latest is the newest. ADAMIC_RELEASES replaces it, so a test serves its own.
const releasesAddress = "https://github.com/system-inc/adamic/releases"

// releaseAssets are the binaries a release carries, by the asset name `adamic-<os>-<arch>`. Any other platform has
// nothing to upgrade to, and is refused by name rather than sent to fetch a file that isn't there.
var releaseAssets = map[string]bool{
	"adamic-darwin-amd64": true,
	"adamic-darwin-arm64": true,
	"adamic-linux-amd64":  true,
	"adamic-linux-arm64":  true,
}

// releaseTag is a release's tag, v<digits>.<digits>.<digits>. The latest release is read from the tag GitHub
// redirects to, so anything else there (no release yet sends /latest to the releases page) is refused by name.
var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// Every request and the run of the downloaded binary are bounded, so an upgrade on a hung network or a binary that
// never answers stops with its reason rather than holding the terminal.
const (
	latestTimeout   = 30 * time.Second
	downloadTimeout = 5 * time.Minute
	versionTimeout  = 30 * time.Second
)

// SHA256SUMS is a line an asset, so a body past this is no release's and is read no further.
const sumsLimit = 1 << 20

// A binary written a moment ago can be busy for a moment more (`ETXTBSY`): a process forked meanwhile holds the
// download's write descriptor until it execs, and exec refuses a file open for writing (go.dev/issue/22315). That
// says nothing of the binary, so its --version is asked again, up to versionBusyAttempts times versionBusyWait apart,
// as go/compiler/build_cache's toolValue asks a tool again.
const (
	versionBusyAttempts = 50
	versionBusyWait     = 20 * time.Millisecond
)

// developmentBuildRefusal is what upgrade says in a dev build, which has no release version to compare with latest.
const developmentBuildRefusal = "this is a dev build, with no release version to compare with the latest; install a release with npm install -g @system-inc/adamic, which npm then keeps current with npm install -g @system-inc/adamic@latest"

// npmInstallRefusal is what upgrade says when this adamic was installed from npm, with where it runs from: npm keeps
// it, so a release upgrade put beside it would leave two adamics on `PATH`, the npm one unchanged.
const npmInstallRefusal = "this adamic was installed by npm, at %s, so npm keeps it current: run npm install -g @system-inc/adamic@latest, or npm update @system-inc/adamic in a project"

// upgradeSettings is everything upgrade reads from outside itself, so a test hands it a server, a root and a link
// directory of its own, a version, and a platform, and never touches the machine's install or the network. releases
// is the releases address, whose /latest redirects to the newest tag and whose /download/<tag>/<file> serves its
// files; root holds a directory a version, `<root>/<version>/adamic`, as install.sh lays them; linkDirectory holds the
// link `adamic`, which names the version in use; version is this build's releaseVersion, empty in a dev build;
// operatingSystem and architecture name the asset to fetch, `runtime.GOOS` and `runtime.GOARCH` in the command; and
// wanted is the exact release `adamic upgrade <version>` asks for, or empty for the latest; executable is where this
// adamic runs from, its links resolved, or empty when that can't be read.
type upgradeSettings struct {
	releases        string
	root            string
	linkDirectory   string
	version         string
	operatingSystem string
	architecture    string
	wanted          string
	executable      string
}

// upgradeCommand is `adamic upgrade [<version>]`, given the version's word, or none for the latest: a word that isn't
// a version is a usage error, exit 2, said in one line (upgradeVersionRefusal). Otherwise it upgrades with the settings
// install.sh reads, this build's version and platform.
func upgradeCommand(arguments []string) int {
	settings := upgradeSettingsFromEnvironment()
	if len(arguments) == 1 {
		wanted, ok := upgradeWanted(arguments[0])
		if !ok {
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, upgradeVersionRefusal(arguments[0]))
			return 2
		}
		settings.wanted = wanted
	}
	return upgrade(settings, os.Stdout, os.Stderr)
}

// upgradeWanted is the release a version's word names, <digits>.<digits>.<digits> after one leading v is dropped, so
// `0.7.4123` and `v0.7.4123`, the tag's spelling, both name 0.7.4123. ok is false for any other word.
func upgradeWanted(word string) (string, bool) {
	version := strings.TrimPrefix(word, "v")
	if _, ok := parseReleaseVersion(version); !ok {
		return "", false
	}
	return version, true
}

// upgradeVersionRefusal is what `adamic upgrade <word>` says in place of the usage when the word isn't a version.
func upgradeVersionRefusal(word string) string {
	return fmt.Sprintf(
		"adamic: upgrade takes a release version, <digits>.<digits>.<digits> or v<digits>.<digits>.<digits>, as in adamic upgrade 0.7.4123; %q isn't one",
		word,
	)
}

// upgradeSettingsFromEnvironment reads the root and the link directory as install.sh does: ADAMIC_INSTALL_ROOT and
// ADAMIC_BIN, else `$HOME/.local/share/adamic` and `$HOME/.local/bin`. With neither variable nor a home, the setting is
// left empty, and upgrade refuses it after the dev-build refusal, which needs no home to say.
func upgradeSettingsFromEnvironment() upgradeSettings {
	settings := upgradeSettings{
		releases:        os.Getenv("ADAMIC_RELEASES"),
		root:            os.Getenv("ADAMIC_INSTALL_ROOT"),
		linkDirectory:   os.Getenv("ADAMIC_BIN"),
		version:         releaseVersion,
		operatingSystem: runtime.GOOS,
		architecture:    runtime.GOARCH,
	}
	if settings.releases == "" {
		settings.releases = releasesAddress
	}
	// An executable that can't be read leaves the setting empty, which is an install upgrade keeps, as before npm
	// installed one: the refusal below is only for an install it can show is npm's.
	if executable, executableError := os.Executable(); executableError == nil {
		settings.executable = executable
		if resolved, resolveError := filepath.EvalSymlinks(executable); resolveError == nil {
			settings.executable = resolved
		}
	}
	if home, homeDirectoryError := os.UserHomeDir(); homeDirectoryError == nil && home != "" {
		if settings.root == "" {
			settings.root = filepath.Join(home, ".local", "share", "adamic")
		}
		if settings.linkDirectory == "" {
			settings.linkDirectory = filepath.Join(home, ".local", "bin")
		}
	}
	return settings
}

// upgrade installs the latest release, or the one settings.wanted names, older or newer, beside the one in use and
// moves the link to it, which is also how a mind rolls back. It returns the exit code: 0 when it did, or when this
// build is already the latest or newer, or already the one wanted, and 1 for any refusal or failure, said on
// diagnostic in one line. What it did goes to output, and an output that can't take it is a failure too.
func upgrade(settings upgradeSettings, output io.Writer, diagnostic io.Writer) int {
	report, upgradeReleaseError := upgradeRelease(settings)
	if upgradeReleaseError != nil {
		// Ignored: exit 1 already reports the failed upgrade, and diagnostic is the only place left to say why.
		fmt.Fprintf(diagnostic, "adamic: upgrade: %v\n", upgradeReleaseError)
		return 1
	}
	if _, writeError := fmt.Fprint(output, report); writeError != nil {
		// Ignored: exit 1 already reports the failed write, and diagnostic is the only place left to say why.
		fmt.Fprintf(diagnostic, "adamic: upgrade: writing the report: %v\n", writeError)
		return 1
	}
	return 0
}

// upgradeRelease is upgrade's work, in the order that keeps a refusal from changing anything: compare with latest, or
// with the version wanted, which needs no lookup of latest, download into the root, check the sha256, run the checked
// binary once for its version, move it into its version's directory, and only then move the link. Its report is the
// lines to print.
func upgradeRelease(settings upgradeSettings) (string, error) {
	if settings.version == "" {
		return "", errors.New(developmentBuildRefusal)
	}
	if installedByNpm(settings.executable) {
		return "", fmt.Errorf(npmInstallRefusal, settings.executable)
	}
	current, ok := parseReleaseVersion(settings.version)
	if !ok {
		return "", fmt.Errorf(
			"this build's version %q isn't <digits>.<digits>.<digits>, so there is nothing to compare with the latest",
			settings.version,
		)
	}
	asset := "adamic-" + settings.operatingSystem + "-" + settings.architecture
	if !releaseAssets[asset] {
		return "", fmt.Errorf(
			"there is no release for %s %s; releases carry adamic-darwin-amd64, adamic-darwin-arm64, adamic-linux-amd64 "+
				"and adamic-linux-arm64",
			settings.operatingSystem,
			settings.architecture,
		)
	}
	if settings.root == "" || settings.linkDirectory == "" {
		return "", errors.New("there is no home directory to install under, so name ADAMIC_INSTALL_ROOT and ADAMIC_BIN")
	}
	var target string
	if settings.wanted != "" {
		wanted, ok := parseReleaseVersion(settings.wanted)
		if !ok {
			return "", fmt.Errorf("the version wanted, %q, isn't <digits>.<digits>.<digits>", settings.wanted)
		}
		if slices.Compare(current[:], wanted[:]) == 0 {
			return "adamic " + settings.version + " is the one in use\n", nil
		}
		// Spelled from its numbers, as a tag is, so 0.7.04 asks for v0.7.4.
		target = fmt.Sprintf("%d.%d.%d", wanted[0], wanted[1], wanted[2])
	} else {
		latestVersion, latestReleaseError := latestRelease(settings.releases)
		if latestReleaseError != nil {
			return "", latestReleaseError
		}
		latest, ok := parseReleaseVersion(latestVersion)
		if !ok {
			return "", fmt.Errorf("the latest release's version %q isn't <digits>.<digits>.<digits>", latestVersion)
		}
		switch slices.Compare(current[:], latest[:]) {
		case 0:
			return "adamic " + settings.version + " is the latest\n", nil
		case 1:
			return "adamic " +
				settings.version +
				" is newer than the latest release, " +
				latestVersion +
				", so nothing changed\n", nil
		}
		target = latestVersion
	}
	// Absolute, so the link names its target from anywhere, and spelled as the caller spells it, as install.sh does.
	root, absolutePathError := filepath.Abs(settings.root)
	if absolutePathError != nil {
		return "", fmt.Errorf("resolving the install root %s: %w", settings.root, absolutePathError)
	}
	linkDirectory, absolutePathError := filepath.Abs(settings.linkDirectory)
	if absolutePathError != nil {
		return "", fmt.Errorf("resolving the link directory %s: %w", settings.linkDirectory, absolutePathError)
	}
	link := filepath.Join(linkDirectory, "adamic")
	// Asked first so a file at the link's place costs no download, and again at the move, which is what it guards.
	if linkReplaceableError := linkReplaceable(link); linkReplaceableError != nil {
		return "", linkReplaceableError
	}
	if createDirectoryError := os.MkdirAll(root, 0o755); createDirectoryError != nil {
		return "", fmt.Errorf("making the install root: %w", createDirectoryError)
	}
	if createDirectoryError := os.MkdirAll(linkDirectory, 0o755); createDirectoryError != nil {
		return "", fmt.Errorf("making the link directory: %w", createDirectoryError)
	}
	binary, installReleaseError := installRelease(settings.releases, root, asset, target)
	if installReleaseError != nil {
		return "", installReleaseError
	}
	if moveLinkError := moveLink(link, binary); moveLinkError != nil {
		return "", fmt.Errorf("installed adamic %s at %s, but %w", target, binary, moveLinkError)
	}
	return "installed adamic " + target + " at " + binary + "\n" + link + " -> " + binary + "\n", nil
}

// installedByNpm is whether executable sits in a node_modules directory, where npm, pnpm, yarn and bun all put the
// platform package's binary that the adamic package's launcher runs, globally or in a project.
func installedByNpm(executable string) bool {
	return slices.Contains(strings.Split(filepath.ToSlash(executable), "/"), "node_modules")
}

// parseReleaseVersion reads <digits>.<digits>.<digits> as its three numbers, compared as numbers, so 0.7.10 is newer
// than 0.7.9, as the strings aren't.
func parseReleaseVersion(version string) ([3]int, bool) {
	var numbers [3]int
	parts := strings.Split(version, ".")
	if len(parts) != len(numbers) {
		return numbers, false
	}
	for index, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return numbers, false
		}
		number, parseError := strconv.Atoi(part)
		if parseError != nil {
			return numbers, false
		}
		numbers[index] = number
	}
	return numbers, true
}

// latestRelease is the version of the release GitHub calls latest, read from where <releases>/latest redirects:
// `.../releases/tag/v0.7.4123`, whose last path segment is the tag. The redirect is read, never followed, so no page is
// fetched to find a version that the address already names.
func latestRelease(releases string) (string, error) {
	address := strings.TrimSuffix(releases, "/") + "/latest"
	client := &http.Client{
		Timeout: latestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, getError := client.Get(address)
	if getError != nil {
		return "", fmt.Errorf("reading the latest release: %w", getError)
	}
	// Ignored: the answer is a redirect whose body is never read, and its Location is all this takes from it, so a
	// failed close loses nothing.
	defer response.Body.Close()
	if response.StatusCode < 300 || response.StatusCode > 399 {
		return "", fmt.Errorf("%s answered %s, not a redirect to the latest release", address, response.Status)
	}
	location, locationError := response.Location()
	if locationError != nil {
		return "", fmt.Errorf(
			"%s answered %s with no Location naming the latest release: %w",
			address,
			response.Status,
			locationError,
		)
	}
	tag := path.Base(location.Path)
	if !releaseTag.MatchString(tag) {
		return "", fmt.Errorf(
			"%s redirects to %s, whose last segment %q isn't a release tag v<digits>.<digits>.<digits>",
			address,
			location,
			tag,
		)
	}
	return strings.TrimPrefix(tag, "v"), nil
}

// installRelease downloads version's asset to a temporary file of its own in the root, so upgrades running at once
// never share one and the move is a rename on one filesystem, and returns where it now is, `<root>/<version>/adamic`.
// The download is checked against SHA256SUMS before anything else is done with it, then run once to say its version,
// and only then moved. Every refusal removes the temporary file and leaves the root as it was.
func installRelease(releases string, root string, asset string, version string) (installed string, installError error) {
	download := strings.TrimSuffix(releases, "/") + "/download/v" + version + "/"
	var sums strings.Builder
	if fetchError := fetch(download+"SHA256SUMS", &sums, sumsLimit); fetchError != nil {
		return "", fetchError
	}
	expected, ok := releaseSum(sums.String(), asset)
	if !ok {
		return "", fmt.Errorf(
			"%sSHA256SUMS has no line for %s, so the download can't be checked; nothing was installed",
			download,
			asset,
		)
	}
	temporary, temporaryFileError := os.CreateTemp(root, ".download-"+asset+".*")
	if temporaryFileError != nil {
		return "", fmt.Errorf("making a temporary file in %s: %w", root, temporaryFileError)
	}
	moved := false
	// The download is removed whenever it wasn't moved into place, and one that can't be removed is named, so the
	// root's stray file is said rather than left in silence.
	defer func() {
		if moved {
			return
		}
		removeError := os.Remove(temporary.Name())
		if removeError == nil {
			return
		}
		if installError == nil {
			installError = fmt.Errorf("removing the download %s: %w", temporary.Name(), removeError)
			return
		}
		installError = fmt.Errorf("%w, and removing the download %s: %w", installError, temporary.Name(), removeError)
	}()
	hash := sha256.New()
	fetchError := fetch(download+asset, io.MultiWriter(temporary, hash), -1)
	closeError := temporary.Close()
	if fetchError != nil {
		return "", fetchError
	}
	if closeError != nil {
		return "", fmt.Errorf("writing %s: %w", temporary.Name(), closeError)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != expected {
		return "", fmt.Errorf(
			"sha256 mismatch for %s: SHA256SUMS says %s, the download is %s; nothing was installed",
			asset,
			expected,
			actual,
		)
	}
	// Checked, so it may run: once, to say which version it is.
	if changeModeError := os.Chmod(temporary.Name(), 0o755); changeModeError != nil {
		return "", fmt.Errorf("making %s executable: %w", temporary.Name(), changeModeError)
	}
	reported, reportedVersionError := reportedVersion(temporary.Name())
	if reportedVersionError != nil {
		return "", fmt.Errorf(
			"the checked %s's --version failed (%w); nothing was installed",
			asset,
			reportedVersionError,
		)
	}
	if reported != version {
		return "", fmt.Errorf("release v%s's %s says it is %q; nothing was installed", version, asset, reported)
	}
	directory := filepath.Join(root, version)
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		return "", fmt.Errorf("making %s: %w", directory, createDirectoryError)
	}
	destination := filepath.Join(directory, "adamic")
	// A version already installed is kept when it is this release's binary, as it is when an upgrade before this one
	// stopped short of the link, or another ran beside it; anything else there is someone's, and isn't replaced.
	information, statError := os.Lstat(destination)
	if statError == nil {
		existing, fileSha256Error := fileSha256(destination)
		if !information.Mode().IsRegular() || fileSha256Error != nil || existing != actual {
			return "", fmt.Errorf(
				"%s is already there and isn't release v%s's %s, whose sha256 is %s, so it is left as it is; nothing was installed",
				destination,
				version,
				asset,
				actual,
			)
		}
		return destination, nil
	}
	if !errors.Is(statError, fs.ErrNotExist) {
		return "", fmt.Errorf("reading %s: %w", destination, statError)
	}
	if renameError := os.Rename(temporary.Name(), destination); renameError != nil {
		return "", fmt.Errorf("moving the checked %s to %s: %w", asset, destination, renameError)
	}
	moved = true
	return destination, nil
}

// fetch writes what address answers to destination, at most limit bytes when limit isn't -1, following redirects
// (GitHub sends a download to its storage) but never off https. Any answer but 2xx is an error naming the address and
// the status, and nothing of its body is written.
func fetch(address string, destination io.Writer, limit int64) error {
	client := &http.Client{Timeout: downloadTimeout, CheckRedirect: httpsRedirectsOnly}
	response, getError := client.Get(address)
	if getError != nil {
		return fmt.Errorf("fetching %s: %w", address, getError)
	}
	// Ignored: the body is read as far as this needs or the read's error is returned, so a failed close loses nothing
	// that reached destination.
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("%s answered %s; nothing was installed", address, response.Status)
	}
	var body io.Reader = response.Body
	if limit != -1 {
		body = io.LimitReader(response.Body, limit)
	}
	if _, copyError := io.Copy(destination, body); copyError != nil {
		return fmt.Errorf("fetching %s: %w", address, copyError)
	}
	return nil
}

// httpsRedirectsOnly follows at most 10 redirects, as net/http does by default, and refuses one that leaves https, as
// install.sh's curl --proto-redir =https does. A plain http address, a test's server, may redirect within http.
func httpsRedirectsOnly(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if previous := via[len(via)-1]; previous.URL.Scheme == "https" && request.URL.Scheme != "https" {
		return fmt.Errorf("refused a redirect from %s to %s, which leaves https", previous.URL, request.URL)
	}
	return nil
}

// releaseSum is asset's sha256 in SHA256SUMS, a line each `<sha256>  <name>`, or `<sha256> *<name>` from a checksum
// written in binary mode, as install.sh reads it.
func releaseSum(sums string, asset string) (string, bool) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && (fields[1] == asset || fields[1] == "*"+asset) {
			return strings.ToLower(fields[0]), true
		}
	}
	return "", false
}

// fileSha256 is a file's sha256 in hex.
func fileSha256(name string) (string, error) {
	file, openError := os.Open(name)
	if openError != nil {
		return "", openError
	}
	// Ignored: the file is only read, and its sum is whole once the copy succeeds, so a failed close changes nothing.
	defer file.Close()
	hash := sha256.New()
	if _, copyError := io.Copy(hash, file); copyError != nil {
		return "", copyError
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// reportedVersion is the second word of a binary's --version's first line, where a release names its version
// (versionLine).
func reportedVersion(binary string) (string, error) {
	var report []byte
	var outputError error
	for attempt := 0; ; attempt++ {
		timeout, cancel := context.WithTimeout(context.Background(), versionTimeout)
		report, outputError = exec.CommandContext(timeout, binary, "--version").Output()
		cancel()
		if !errors.Is(outputError, syscall.ETXTBSY) || attempt == versionBusyAttempts {
			break
		}
		time.Sleep(versionBusyWait)
	}
	if outputError != nil {
		return "", outputError
	}
	first, _, _ := strings.Cut(string(report), "\n")
	words := strings.Fields(first)
	if len(words) < 2 {
		return "", fmt.Errorf("its first line %q names no version", first)
	}
	return words[1], nil
}

// linkReplaceable refuses a link path holding anything but a link, a file or a directory someone put there, which
// upgrade won't replace. A missing link is made.
func linkReplaceable(link string) error {
	information, statError := os.Lstat(link)
	if errors.Is(statError, fs.ErrNotExist) {
		return nil
	}
	if statError != nil {
		return fmt.Errorf("reading %s: %w", link, statError)
	}
	if information.Mode()&fs.ModeSymlink == 0 {
		kind := "a file"
		if information.IsDir() {
			kind = "a directory"
		}
		return fmt.Errorf(
			"%s is %s, not a link, so it is left as it is and nothing was installed; move it, or name another ADAMIC_BIN",
			link,
			kind,
		)
	}
	return nil
}

// moveLink points link at binary in one step: a new link at a name of its own in the link's directory, renamed over
// the old, so the command never names no binary and two upgrades at once never write one half-made. A rollback is
// the same move to an older version's binary.
func moveLink(link string, binary string) error {
	if linkReplaceableError := linkReplaceable(link); linkReplaceableError != nil {
		return linkReplaceableError
	}
	temporary := filepath.Join(filepath.Dir(link), ".adamic-link-"+rand.Text())
	if symlinkError := os.Symlink(binary, temporary); symlinkError != nil {
		return fmt.Errorf("making a link at %s: %w", temporary, symlinkError)
	}
	if renameError := os.Rename(temporary, link); renameError != nil {
		// The new link is removed so a failed move leaves the directory as it was, and one that can't be removed is
		// named, so whoever reads the refusal knows what was left there.
		if removeError := os.Remove(temporary); removeError != nil {
			return fmt.Errorf(
				"pointing %s at %s: %w, and removing the new link %s: %w",
				link,
				binary,
				renameError,
				temporary,
				removeError,
			)
		}
		return fmt.Errorf("pointing %s at %s: %w", link, binary, renameError)
	}
	return nil
}
