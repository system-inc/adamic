package whole_suite

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/cohere_check"
)

// BoxName is the step's name.
const BoxName = "Box"

// BoxDescription says what the step checks.
const BoxDescription = "the box an Integrate, a Preview, a Warm or a ReleaseCandidate runs on holds what Adamic's " +
	"suite needs, read in seconds " +
	"before any other step: the image at the block, a memory layout ThreadSanitizer starts under, room for the " +
	"suite's scratch, the WASI SDK, wasmtime and Node the suite's lanes run with at the judged tree's pins, the " +
	"gate inputs the image lays for the suite's tests, and every module the judged commit's build names in the " +
	"image's offline cache; a box short of any holds the run not now naming each fix, and every other run skips it, " +
	"as Tests does"

// A box short of what the suite needs costs a whole Tests run to find, 40 to 60 minutes, and is never the change's
// fault: Adamic's first pull request through GitHub's merge queue took five rounds, four of them the box's (a module
// cache without the steward-go its go.mod named, a kernel whose layout ThreadSanitizer refused, a project quota run
// out of inodes). Box reads each before anything runs, every probe to its end, and answers once: NotNow listing every
// gap with its fix, so a person or Loom fixes them all at once and the run goes to a box that holds them.

// The kernel lets root alone read its mmap_rnd_bits, how many bits of randomness each mmap's address takes, so a
// job's user is refused it (Golem, J-9f8709w), and the layout probe reads the value from the first of three sources
// that says it: the kernel's own value, layoutPath; the sysctl files the box boots with, read as systemd-sysctl and
// `sysctl --system` read them, each file of the drop-in directories by its name, the first directory's taking it, in
// the order of their names, then layoutSettingsFile last, the last setting winning; and the kernel's built-in default,
// CONFIG_ARCH_MMAP_RND_BITS in the build configuration under kernelConfigDirectory of the release kernelReleasePath
// names, which is 32 on Ubuntu's kernels since 23.10 and was Cloud's with no sysctl file.
const (
	layoutPath            = "/proc/sys/vm/mmap_rnd_bits"
	layoutSettingsFile    = "/etc/sysctl.conf"
	kernelReleasePath     = "/proc/sys/kernel/osrelease"
	kernelConfigDirectory = "/boot"
)

// layoutSettingsDirectories are the drop-in directories of sysctl files, a file in an earlier one taking the place
// of a file of the same name in a later one.
var layoutSettingsDirectories = []string{
	"/etc/sysctl.d",
	"/run/sysctl.d",
	"/usr/local/lib/sysctl.d",
	"/usr/lib/sysctl.d",
}

// layoutKey is the setting's name as a sysctl file spells it, with dots, and kernelLayoutKey the kernel build
// configuration's name for its default.
const (
	layoutKey       = "vm.mmap_rnd_bits"
	kernelLayoutKey = "CONFIG_ARCH_MMAP_RND_BITS"
)

// layoutBitsMost is the most mmap_rnd_bits ThreadSanitizer starts under on linux/amd64: above it TSan's shadow
// memory can't be mapped and every -race test binary refuses to start (TestParallel*Tsan, TestRuntimeStatics*). It is
// the value Golem's /etc/sysctl.d/60-loom-tsan.conf sets, read on Golem in J-9f8709w.
const layoutBitsMost = 28

// The least free room the suite's scratch root (scratchRootOf) holds for its scratch: a whole cold run's peak, as the
// Tests step says it on every run (scratchUse), plus about a quarter. The inode peak is near 470,000 (#316's merge on
// Cloud, J-bm2k1cf, lanes on, every product built), and the bytes peak 52.8 GiB (#347's, J-x27at00, its products
// layer in the same scratch: 997,544 inodes and 364.7 GiB free at the start, 618,600 and 311.9 GiB the least left). A
// warm run uses far less (#346's, J-xt4bbgv: 219,177 inodes and 3.3 GiB), but a box can't know before it runs how many
// products it will find, so the floor holds for a cold one. A job's scratch on Cloud holds 1,000,000 inodes
// (#pbv8dkj).
const (
	inodesFloor = 600_000
	bytesFloor  = 75 << 30
)

// boxScratchPrefix opens the name of the step's scratch in its scratch root (scratchRootOf), the suite's, which holds
// the tree the modules probe copies.
const boxScratchPrefix = "adamic-box-"

// cohereListExit is the modules script's exit for a listing of cohere's build that failed when the tree's didn't.
const cohereListExit = 95

// modulesScript lists every package the judged tree's build and tests read, handed the tree and the block as $1 and
// $2, opened as suiteScript opens so go reads the modules with the image's variables and the module cache
// sandboxed-job.sh chooses. Then, handed the tree's cohere checkout as $3, it lists the packages cohere's command
// reads there, as CohereCheck builds it (cgo off, without its unset variables), since a module cohere needs is one
// the image's cache must hold too (J-b2hnrht: steward-go v0.9.1, which the tree's own listing never names). Both
// listings run; the tree's failure ends it with listExit and cohere's alone with cohereListExit. go list's own
// listing goes nowhere: only what it says when it can't load a module is read. go list writes its module index to Go's
// cache, so the runner's Go cache, handed as $4 and $5 (runnerCaches' goCacheArguments), is laid back as the suite
// lays it (goCacheScript): otherwise go would write its own layout into the layer `GOCACHE` names.
var modulesScript = fmt.Sprintf(`cd -P "$1" || exit %[1]d
. "$2/%[2]s" || exit %[1]d
. go/setup/sandboxed-job.sh || exit %[1]d
%[7]ssandboxed_repositories || exit %[1]d
tree=0 cohere=0
go list -deps -test ./... > /dev/null || tree=$?
if [ -n "$3" ]; then
	(cd "$3" && exec env %[5]s CGO_ENABLED=0 go list -deps %[6]s > /dev/null) || cohere=$?
fi
[ "$tree" = 0 ] || exit %[3]d
[ "$cohere" = 0 ] || exit %[4]d
`, environmentExit, environmentScript, listExit, cohereListExit,
	"-u "+strings.Join(cohere_check.UnsetVariables, " -u "), cohere_check.CommandPackage, goCacheScript(4, "box"))

// moduleMissing is what go says on a line when it couldn't load a module from the offline cache: the lookup it would
// make is turned off, no module the cache holds provides the package, or the cache's download directory, read-only in
// the image, can't take the module go would fetch (as go_checks' unfetched reads it, J-w3pn5w0). A missing go.sum
// entry is no such line: the go.sum is the candidate's, and every box would meet it, so it is red.
var moduleMissing = regexp.MustCompile(`module lookup disabled|cannot find module|/cache/download/`)

// moduleVersion is one module at one version as go names it on such a line, `<module>@<version>`.
var moduleVersion = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._~/-]*@v[0-9][A-Za-z0-9._+-]*`)

// boxProbes is what Box reads of the machine beyond the block, each a field so a test plants a gap.
type boxProbes struct {
	// The layout's three sources (layoutPath and the rest), each a field so a test lays its own, read only when
	// layoutRead says the box is linux/amd64, the one platform whose ThreadSanitizer refuses a layout this way.
	layoutPath                string
	layoutSettingsDirectories []string
	layoutSettingsFile        string
	kernelReleasePath         string
	kernelConfigDirectory     string
	layoutRead                bool
	// lookup reads the variable naming the job's scratch, as os.LookupEnv reads the process's, for the scratch root the
	// suite's scratch and the step's own go in (scratchRootOf), and inodesFloor and bytesFloor are the least that root
	// must hold free.
	lookup      func(name string) (string, bool)
	inodesFloor uint64
	bytesFloor  uint64
}

// Box is the step, its image read from block (Block on a box Loom lays). It runs exactly when Tests runs, skipping
// any other run and refusing one with no history (judgedCommit), and reads the box's four probes (proveBox).
func Box(block string) func(stepContext *steward.Context) error {
	return func(stepContext *steward.Context) error {
		return proveBox(stepContext, block, boxProbes{
			layoutPath:                layoutPath,
			layoutSettingsDirectories: layoutSettingsDirectories,
			layoutSettingsFile:        layoutSettingsFile,
			kernelReleasePath:         kernelReleasePath,
			kernelConfigDirectory:     kernelConfigDirectory,
			layoutRead:                runtime.GOOS == "linux" && runtime.GOARCH == "amd64",
			lookup:                    os.LookupEnv,
			inodesFloor:               inodesFloor,
			bytesFloor:                bytesFloor,
		})
	}
}

// proveBox reads the box through probes: the image at block, ThreadSanitizer's layout, the scratch's free room, the
// lanes' tools and the gate inputs, and every module the judged commit names in the image's offline cache. Each probe
// runs to its end, the lanes' and the modules' only with an image to run in, and each gap is a fix in the one NotNow
// they all end in. A box with no gap judges: a refusal or a red go list is the run's own. A box with a gap judges
// nothing, since its next box answers the same commit in seconds, and what the modules probe ended with is said on
// the step's output instead.
func proveBox(stepContext *steward.Context, block string, probes boxProbes) error {
	commit, history, judgedError := judgedCommit(stepContext)
	if judgedError != nil {
		return judgedError
	}
	gaps := []string{}
	image := filepath.Join(block, environmentScript)
	_, imageError := os.Stat(image)
	if imageError != nil {
		gaps = append(gaps, fmt.Sprintf("this box holds no image at %s (%v): lay the block Loom lays for Adamic, "+
			"since the suite runs in the image's toolchain and caches", image, unwrapped(imageError)))
	} else {
		boxSaid(stepContext, "image: %s is there", image)
	}
	gaps = append(gaps, layoutGaps(stepContext, probes)...)
	root := scratchRoot(stepContext, BoxName, probes.lookup)
	gaps = append(gaps, headroomGaps(stepContext, probes, root)...)
	var red *report.Failure
	var ended error
	if imageError != nil {
		boxSaid(stepContext, "modules: not read, since go list runs in the image this box lacks")
		boxSaid(stepContext, "lanes: not read, since the lanes' tools and the gate inputs are the image's")
	} else {
		// Ignored: Box settles no product, so a product cache it can't take is the Tests step's to say.
		caches, _ := runnerCachesOf(probes.lookup)
		modules := readModules(stepContext, commit, history, block, root, caches)
		gaps = append(gaps, modules.gaps...)
		red = modules.red
		ended = modules.ended
	}
	if len(gaps) > 0 {
		if red != nil {
			boxSaid(stepContext, "modules: go list also failed, the candidate's own, for the box without these "+
				"gaps to judge: %s", red.Message)
		}
		if ended != nil {
			boxSaid(stepContext, "modules: the probe also ended: %v", ended)
		}
		return steward.NotNow(fmt.Sprintf("this box lacks what Adamic's suite needs to judge %s, %d %s: %s", commit,
			len(gaps), countedGaps(len(gaps)), strings.Join(gaps, "; ")))
	}
	if ended != nil {
		return ended
	}
	if red != nil {
		return stepContext.Fail(*red)
	}
	return nil
}

// layoutGaps is ThreadSanitizer's layout probe: on linux/amd64, mmap_rnd_bits above layoutBitsMost, read from the
// first of its three sources that says it (layoutOf), is a gap naming the setting that fixes it. The line it writes
// names the source, so a reader sees why. A box where none says anything, or that isn't linux/amd64, is said on the
// step's output and is no gap: an unknown names no fix.
func layoutGaps(stepContext *steward.Context, probes boxProbes) []string {
	if !probes.layoutRead {
		boxSaid(stepContext, "ThreadSanitizer layout: not read on %s/%s, read on linux/amd64 alone", runtime.GOOS,
			runtime.GOARCH)
		return nil
	}
	bits, source, found := layoutOf(stepContext, probes)
	if !found {
		boxSaid(stepContext, "ThreadSanitizer layout: not known, since none of its sources says it")
		return nil
	}
	if bits > layoutBitsMost {
		return []string{fmt.Sprintf("%s is %d, read from %s, above the %d ThreadSanitizer starts under, so every "+
			"-race test would refuse to start: set %s=%d, as Golem's /etc/sysctl.d/60-loom-tsan.conf does",
			layoutKey, bits, source, layoutBitsMost, layoutKey, layoutBitsMost)}
	}
	boxSaid(stepContext, "ThreadSanitizer layout: %s is %d, read from %s, at most %d", layoutKey, bits, source,
		layoutBitsMost)
	return nil
}

// layoutOf is mmap_rnd_bits from the first of probes' sources that says it, and the source as the step's words name
// it: the kernel's own value, then the sysctl files (layoutSetting), then the kernel's built-in default
// (kernelDefault). Each source that can't be read is said on the step's output.
func layoutOf(stepContext *steward.Context, probes boxProbes) (int, string, bool) {
	content, readError := os.ReadFile(probes.layoutPath)
	if readError == nil {
		if bits, parseError := strconv.Atoi(strings.TrimSpace(string(content))); parseError == nil {
			return bits, probes.layoutPath, true
		}
		boxSaid(stepContext, "ThreadSanitizer layout: %s holds %q, which isn't a number", probes.layoutPath,
			strings.TrimSpace(string(content)))
	} else {
		boxSaid(stepContext, "ThreadSanitizer layout: %s can't be read: %v", probes.layoutPath, unwrapped(readError))
	}
	if bits, file, found := layoutSetting(stepContext, probes); found {
		return bits, file, true
	}
	boxSaid(stepContext, "ThreadSanitizer layout: no sysctl file sets %s", layoutKey)
	return kernelDefault(stepContext, probes)
}

// layoutSetting is the mmap_rnd_bits the box's sysctl files set, with the file that sets it, and found false when
// none does. The files are read in systemd-sysctl's order: each `*.conf` of probes' drop-in directories by its name,
// the first directory's taking it, in the order of their names, then the settings file last, so the last setting
// wins. A line is `<key> = <value>`, its key spelled with dots or slashes and opened with a `-` when sysctl is to let
// its failure go; a comment, opened by `#` or `;`, never spells the key. A file that can't be read is said on the
// step's output and sets nothing.
func layoutSetting(stepContext *steward.Context, probes boxProbes) (int, string, bool) {
	byName := map[string]string{}
	for _, directory := range probes.layoutSettingsDirectories {
		// Ignored: Glob fails only on a malformed pattern, and this one is the step's own.
		files, _ := filepath.Glob(filepath.Join(directory, "*.conf"))
		for _, file := range files {
			if _, taken := byName[filepath.Base(file)]; !taken {
				byName[filepath.Base(file)] = file
			}
		}
	}
	ordered := []string{}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		ordered = append(ordered, byName[name])
	}
	bits, setIn, found := 0, "", false
	for _, file := range append(ordered, probes.layoutSettingsFile) {
		content, readError := os.ReadFile(file)
		if errors.Is(readError, fs.ErrNotExist) && file == probes.layoutSettingsFile {
			continue
		}
		if readError != nil {
			boxSaid(stepContext, "ThreadSanitizer layout: %s can't be read: %v", file, unwrapped(readError))
			continue
		}
		for line := range strings.Lines(string(content)) {
			key, value, isSetting := strings.Cut(strings.TrimSpace(line), "=")
			key = strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(key), "-"), "/", ".")
			if !isSetting || key != layoutKey {
				continue
			}
			if set, parseError := strconv.Atoi(strings.TrimSpace(value)); parseError == nil {
				bits, setIn, found = set, file, true
			}
		}
	}
	return bits, setIn, found
}

// kernelDefault is the kernel's built-in mmap_rnd_bits, CONFIG_ARCH_MMAP_RND_BITS in the build configuration of the
// release the box runs, `config-<release>` under probes' kernel configuration directory, and the source as the step's
// words name it, found false when it can't be read.
func kernelDefault(stepContext *steward.Context, probes boxProbes) (int, string, bool) {
	release, releaseError := os.ReadFile(probes.kernelReleasePath)
	if releaseError != nil {
		boxSaid(stepContext, "ThreadSanitizer layout: %s can't be read: %v", probes.kernelReleasePath,
			unwrapped(releaseError))
		return 0, "", false
	}
	name := "config-" + strings.TrimSpace(string(release))
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		boxSaid(stepContext, "ThreadSanitizer layout: %s names the release %q, which is no file name",
			probes.kernelReleasePath, strings.TrimSpace(string(release)))
		return 0, "", false
	}
	configuration := filepath.Join(probes.kernelConfigDirectory, name)
	content, readError := os.ReadFile(configuration)
	if readError != nil {
		boxSaid(stepContext, "ThreadSanitizer layout: %s can't be read: %v", configuration, unwrapped(readError))
		return 0, "", false
	}
	for line := range strings.Lines(string(content)) {
		value, isDefault := strings.CutPrefix(strings.TrimSpace(line), kernelLayoutKey+"=")
		if !isDefault {
			continue
		}
		if bits, parseError := strconv.Atoi(value); parseError == nil {
			return bits, configuration + "'s " + kernelLayoutKey + ", the kernel's default", true
		}
	}
	boxSaid(stepContext, "ThreadSanitizer layout: %s sets no %s", configuration, kernelLayoutKey)
	return 0, "", false
}

// headroomGaps is the headroom probe: the free inodes and bytes of the filesystem root is on, the scratch root the
// suite's scratch goes in (scratchRootOf), each below its floor a gap naming what to free. A filesystem that counts no
// inodes, as btrfs doesn't, has no inode floor to meet, and one that can't be read is said on the step's output and is
// no gap, since the suite may still run there.
func headroomGaps(stepContext *steward.Context, probes boxProbes, root string) []string {
	room, roomError := freeRoomOf(root)
	if roomError != nil {
		boxSaid(stepContext, "headroom: %s can't be read: %v", root, roomError)
		return nil
	}
	gaps := []string{}
	if !room.counted {
		boxSaid(stepContext, "headroom: %s's filesystem counts no inodes, so none run out", root)
	} else if room.inodes < probes.inodesFloor {
		gaps = append(gaps, fmt.Sprintf("%s, on %s, holds %d free inodes, fewer than the %d a cold suite's scratch "+
			"takes at least: free them, or raise the box's quota", root, mountOf(root), room.inodes,
			probes.inodesFloor))
	}
	if room.bytes < probes.bytesFloor {
		gaps = append(gaps, fmt.Sprintf("%s, on %s, holds %s free, less than the %s a cold suite's scratch takes at "+
			"least: free them, or raise the box's quota", root, mountOf(root), gibibytes(room.bytes),
			gibibytes(probes.bytesFloor)))
	}
	boxSaid(stepContext, "headroom: %s, on %s, holds %d free inodes and %s free, its floors %d and %s", root,
		mountOf(root), room.inodes, gibibytes(room.bytes), probes.inodesFloor, gibibytes(probes.bytesFloor))
	return gaps
}

// modulesRead is how the probes that read the judged tree ended: gaps of the box's, each lane tool it lacks, each
// module its offline cache lacks or a stage of the box's own that couldn't run; red, go list's failure that is the
// candidate's own; and ended, a refusal or hold the probes' copy answered, returned as it is.
type modulesRead struct {
	gaps  []string
	red   *report.Failure
	ended error
}

// readModules is the probes that read the judged tree: commit copied from history (copyCommit) into a scratch of the
// step's own in root, the scratch root, the scratch removed after whatever they said, then the lanes probe (readLanes)
// and the modules probe (listModules) run over it, go reading the runner's Go cache in caches, every gap of both kept.
func readModules(
	stepContext *steward.Context,
	commit string,
	history string,
	block string,
	root string,
	caches runnerCaches,
) modulesRead {
	scratch, scratchError := os.MkdirTemp(root, boxScratchPrefix)
	if scratchError != nil {
		return modulesRead{gaps: []string{fmt.Sprintf("this box can't make a scratch directory to copy %s into: %v",
			commit, scratchError)}}
	}
	defer removeScratch(stepContext.StandardOutput, BoxName, root, boxScratchPrefix, scratch)
	tree := filepath.Join(scratch, treeName)
	if copyError := copyCommit(history, commit, tree); copyError != nil {
		return modulesRead{ended: copyError}
	}
	temporary := filepath.Join(scratch, temporaryName)
	if makeError := os.Mkdir(temporary, 0o700); makeError != nil {
		return modulesRead{gaps: []string{fmt.Sprintf("this box can't make go list's temporary directory: %v",
			makeError)}}
	}
	laneGaps := readLanes(stepContext, tree, block)
	listed := listModules(stepContext, commit, tree, block, temporary, caches)
	listed.gaps = append(laneGaps, listed.gaps...)
	return listed
}

// listModules is the modules probe: modulesScript run over tree, commit's copy, go list's temporary directory
// temporary, and the runner's Go cache in caches. A go list that names a module the offline cache lacks is a gap
// naming each; any other failure of go list is the candidate's, since the Tests step would meet it too.
func listModules(
	stepContext *steward.Context,
	commit string,
	tree string,
	block string,
	temporary string,
	caches runnerCaches,
) modulesRead {
	cohere := ""
	for _, directory := range cohere_check.SourceDirectories {
		module := filepath.Join(tree, filepath.FromSlash(directory), "go.mod")
		if information, statError := os.Stat(module); statError == nil && information.Mode().IsRegular() {
			cohere = directory
			break
		}
	}
	arguments := []string{"-c", modulesScript, "adamic-box", tree, block, cohere}
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "bash",
		Arguments: append(arguments, caches.goCacheArguments()...),
		Variables: map[string]string{"TMPDIR": temporary, "GOTMPDIR": temporary},
		// As the suite runs: sandboxed-job.sh's caches go under `TMPDIR`, inside the step's scratch.
		Unset: []string{jobScratchVariable},
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return modulesRead{ended: runError}
		}
		return modulesRead{gaps: []string{fmt.Sprintf("bash couldn't run go list on this box: %v", runError)}}
	}
	lines := ran.Lines()
	switch ran.ExitCode {
	case 0:
		listed := "and no cohere checkout holds a go.mod in " + strings.Join(cohere_check.SourceDirectories, " or ") +
			", so CohereCheck builds none"
		if cohere != "" {
			listed = "and cohere's build in " + cohere
		}
		boxSaid(stepContext, "modules: go list loaded every module offline at %s in %.0f s: the tree's packages "+
			"and their tests, %s", commit, ran.Seconds, listed)
		return modulesRead{}
	case -1:
		return modulesRead{gaps: []string{fmt.Sprintf("a signal stopped go list before it ended, as a box out of "+
			"memory does: %s", lastLine(lines))}}
	case gapExit:
		return modulesRead{gaps: []string{fmt.Sprintf("the box's lay of %s left a gap sandboxed_repositories can't "+
			"prove: %s", commit, lastLine(lines))}}
	case environmentExit:
		return modulesRead{ended: steward.Refuse(fmt.Sprintf("the box's image at the block couldn't set up %s's "+
			"tree, so go list read nothing: %s", commit, lastLine(lines)))}
	}
	if missing := missingModules(lines); len(missing) > 0 {
		return modulesRead{gaps: []string{fmt.Sprintf("the image's offline module cache lacks %s, which %s's "+
			"build or its cohere's names: lay them in the image's cache, as its next build does",
			strings.Join(missing, ", "), commit)}}
	}
	switch ran.ExitCode {
	case listExit:
		return modulesRead{red: &report.Failure{
			Message: fmt.Sprintf("go list -deps -test ./... failed at %s, so its packages can't be loaded, and the "+
				"suite would meet the same", commit),
			Lines: lines,
		}}
	case cohereListExit:
		// Refused, as CohereCheck refuses a cohere that won't build: there would be no cohere to judge by.
		return modulesRead{ended: steward.Refuse(fmt.Sprintf("cohere at %s's pin in %s doesn't load (go list "+
			"-deps %s failed) for a reason other than a module the cache lacks, so CohereCheck would have no "+
			"cohere to judge by: %s", commit, cohere, cohere_check.CommandPackage, lastLine(lines)))}
	}
	return modulesRead{red: &report.Failure{
		Message: fmt.Sprintf("go list's run over %s exited %d, so its packages can't be loaded", commit,
			ran.ExitCode),
		Lines: lines,
	}}
}

// missingModules are the modules go's lines say the offline cache lacks (moduleMissing), each `<module>@<version>`
// once and sorted. A line that names no version names the modules go was fetching when it failed, each said on a
// `go: downloading <module> <version>` line before it, as go names a package's import whose module the read-only cache
// can't take (J-ca3038v); and a line that names neither is kept whole, so a missing module is never dropped for its
// wording.
func missingModules(lines []string) []string {
	fetching := []string{}
	for _, line := range lines {
		if fields := strings.Fields(line); len(fields) == 4 && fields[0] == "go:" && fields[1] == "downloading" {
			fetching = append(fetching, fields[2]+"@"+fields[3])
		}
	}
	missing := []string{}
	for _, line := range lines {
		if !moduleMissing.MatchString(line) {
			continue
		}
		named := moduleVersion.FindAllString(line, -1)
		if len(named) == 0 {
			named = fetching
		}
		if len(named) == 0 {
			named = []string{strings.TrimSpace(line)}
		}
		for _, module := range named {
			if !slices.Contains(missing, module) {
				missing = append(missing, module)
			}
		}
	}
	slices.Sort(missing)
	return missing
}

// boxSaid writes one line of the step's on its output, opened with its name.
func boxSaid(stepContext *steward.Context, format string, arguments ...any) {
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, BoxName+": "+format+"\n", arguments...)
}

// countedGaps is "gap" or "gaps", as count reads.
func countedGaps(count int) string {
	if count == 1 {
		return "gap"
	}
	return "gaps"
}

// gibibytes is bytes in GiB, to one place.
func gibibytes(bytes uint64) string {
	return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
}
