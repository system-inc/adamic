// Package toolchain says which program a build runs for a tool's name, and the environment it runs with, so that what a
// product's bytes depend on is what its key reads and nothing of the machine slips past it (#eehjrv6, the static census
// of what adamic reads beyond its declared inputs). It imports nothing of adamic's: every package that runs go or git
// for a key or a product asks here.
//
// # Which program
//
// Path resolves a bare name the way a box's env.sh lays its tools out (go/setup/setup.sh, go/setup/write-env.sh): under
// ADAMIC_TOOLS, first <tools>/bin/<name> (clang, clang++, llvm-symbolizer and node are linked or installed there), then
// <tools>/go/bin/<name> (go and gofmt, when setup installed Go itself), the order env.sh's `PATH` puts them in.
// A name not there is looked up on `PATH`, as before, since a developer's Mac has no tools directory and a box whose
// installed go answered setup's check has none under it either. Under ADAMIC_SANDBOX=1 that fallback is gone: a tool
// is found under ADAMIC_TOOLS or the build fails, naming it, rather than running whatever `PATH` holds.
//
// # Which environment
//
// The rule: a variable that can change what a build produces is either read by the key or not passed. A variable passed
// that the key doesn't read must provably not change a product's bytes. Nothing else of the caller's environment
// reaches a tool: not GIT_DIR, GIT_INDEX_FILE or GIT_WORK_TREE from a hook that runs the tests, not `GOROOT`,
// `GODEBUG`, GOFIPS140, GO111MODULE, `GOARM`, GO386 or the other per-architecture variables the key doesn't ask go
// about, not `SDKROOT`, LD_LIBRARY_PATH, DYLD_*, PKG_CONFIG, AR or CGO_FFLAGS, and none of adamic's own ADAMIC_*
// variables but the shared cache's.
//
// Environment, for go (and any other tool a build runs), passes these from the caller when they are set:
//
//   - GoSettings, every variable build_cache's key reads through go env (`GOOS`, `GOARCH`, GOAMD64, GOARM64,
//     `GOEXPERIMENT`, `GOFLAGS`, `GOWORK`, CGO_ENABLED, CC, CXX, CGO_CFLAGS, CGO_CPPFLAGS, CGO_CXXFLAGS, CGO_LDFLAGS,
//     `GOTOOLCHAIN`): passed because the key asks go itself, under this same environment, what each resolves to.
//     `GOTOOLCHAIN` passes as it is set (auto on the cloud boxes, so a box whose go is older than go.mod's fetches the
//     release go.mod names, and local on Workshop's gate): the key names the release it selects, never the policy, so
//     forcing local would fail an auto box's build without making any key truer.
//   - Where go keeps and fetches things, which build_cache's goSetting names as locations and never values (`GOCACHE`,
//     `GOMODCACHE`, `GOPATH`, `GOTMPDIR`, `GOCACHEPROG`, `GOPROXY`, `GOSUMDB`, `GONOSUMDB`, `GONOSUMCHECK`,
//     `GONOPROXY`, `GOPRIVATE`, `GOINSECURE`, `GOVCS`, `GOAUTH`): a cached action is go's own content-addressed answer
//     and a module is checked against go.sum, which the key hashes, so neither can change bytes. `GOCACHEPROG`'s own
//     ADAMIC_GOCACHE_* settings pass with it; go/command/adamic_go_cache_program/gocacheprog-identity.sh proves a build
//     through that cache is byte for byte go's own.
//   - `HOME`, XDG_CACHE_HOME and XDG_CONFIG_HOME: go finds its build cache and `GOPATH` under them when `GOCACHE` and
//     `GOPATH` are unset (it refuses to build with neither `GOCACHE` nor a home), and its telemetry under the
//     configuration directory, which a trace classes as go's bookkeeping (build_cache's settleFacts) only where go put
//     it. Its configuration file under them is never read (`GOENV=off` below), so a home holds nothing a build reads.
//   - `TMPDIR`: where go and the C compiler write scratch files, removed when they finish. -trimpath and cgo's own
//     prefix maps keep the name out of the bytes.
//   - `GOCOVERDIR`: where a program built with coverage writes its counters when it exits, read by nothing a build
//     does, so it never changes a product's bytes. Passed so a covered child a test starts through Environment (a test
//     running its own binary again, os.Args[0]) writes its counters beside its parent's, where Loom's runner reads what
//     the child executed (#2pxxnme, Node's refinement 3); dropped, the child writes none and its unit can't be
//     narrowed.
//   - PWD: how the caller spells its working directory (/var or /private/var on a Mac). A program trusts it only once
//     it has checked it names its own directory (os.Getwd), so a tool run elsewhere ignores it, and one run where the
//     caller stands spells its directory as the caller does, which a workspace file naming a module by that spelling
//     needs (go matches go.work's use lines against it). exec.Cmd sets it to the command's Dir only for a command
//     with no Env of its own, which Command's never is, so a command run in another directory goes through CommandIn
//     or GitCommandIn, which set Dir and PWD together: with the caller's PWD a C compiler records getcwd's resolved
//     spelling (/private/tmp on a Mac) as the debug info's directory, which a prefix map of the unresolved one misses
//     (native's TestSplitBuildsNameNoPlaceOfTheirInputs, from Compiler's conversion).
//   - `PATH`, with ADAMIC_TOOLS's bin and go/bin directories put first when they exist, as env.sh puts them: go finds
//     the C compiler a cgo build runs on `PATH`, and Path must find the same one, or the key's report of the compiler
//     would name another than the build ran. `PATH` is a selector whose selection the key reads (the tool's report).
//   - TZ: the time zone a tool keeps from its caller. Without it, a Go tool, glibc and node read the machine's zone
//     file, /etc/localtime, and a traced build keys it, so a product built where the zone is Denver misses on a box set
//     to Los Angeles (Server, Oct 12: 742 read sets held it). A unit's environment sets TZ=UTC, and carried here it
//     reaches every tool, which then reads no zone file at all.
//   - DEVELOPER_DIR: on macOS it selects the Xcode whose clang /usr/bin/clang runs. Like `PATH` it selects, and the
//     compiler's report the key holds is the selected one's: dropping it would build with one clang and key another.
//   - `GOMAXPROCS`, `GOGC` and `GOMEMLIMIT`: how hard the go command works (its -p and the compiler's -c), never what
//     it writes. Go builds the same bytes at any parallelism, which is why the key already drops `GOFLAGS`' -p.
//   - HTTP_PROXY, HTTPS_PROXY, NO_PROXY, ALL_PROXY (either case), SSL_CERT_FILE and SSL_CERT_DIR: how a box reaches
//     the module proxy and the toolchain download, whose content go.sum and the release's own checksum fix.
//
// and sets these when the caller sets neither:
//
//   - CC=clang and CXX=clang++, each with --target=<triple> for the build's `GOOS` and `GOARCH` (Compilers): the
//     resolver's clang, by its name, which go finds on Environment's `PATH` (the tools directory first, as Path finds
//     it). Unset, go's default on Linux is gcc from `PATH`, and the naughty list's run (#eehjrv6) found cgo running the
//     machine's gcc, as and ld in 66 units and products: a compiler no key named. By its name, a key reads CC the same
//     on every machine building for one platform, and build_cache keys the compiler itself by its report, its install
//     place dropped (Tool). A machine without clang fails a cgo build naming clang, and never falls back to gcc. (Loom,
//     Oct 12: one re-key of every cgo product, the run after the gate being uncached anyway.) The triple is the one
//     native's builds pass (#5xsd2ha), so a `GOARCH=arm64` build's cgo compiles for aarch64-linux-gnu, never for the
//     box it runs on.
//
// and sets these, whatever the caller had:
//
//   - `GOENV=off`: go's configuration file (~/Library/Application Support/go/env on a Mac, ~/.config/go/env on Linux)
//     is a second source of every go setting, under the home, which go env reports merged so the key read it, but no
//     two machines share. The release's own `$GOROOT/go.env` (`GOPROXY`, `GOSUMDB`, `GOTOOLCHAIN=auto`) is still read:
//     it is part of the release the key names.
//   - ZERO_AR_DATE=1: Apple's ar stamps the time into an archive's symbol table, so a c-archive built twice a second
//     apart differs (go/command/adamic_go_cache_program/gocacheprog-identity.sh, measured Oct 9). With it, ar writes
//     zero, and the bytes stop depending on the clock. Other archivers ignore it.
//
// GitEnvironment, for git, passes only `PATH` (as Environment spells it), `TMPDIR` and DEVELOPER_DIR (/usr/bin/git on a
// Mac is Xcode's), and sets GIT_CONFIG_GLOBAL=/dev/null and GIT_CONFIG_NOSYSTEM=1 (no ~/.gitconfig, no /etc/gitconfig:
// their core.autocrlf, filters and aliases change what git answers), core.excludesFile and core.attributesFile to
// /dev/null (both default under the home even with no global configuration), and LC_ALL=C. No `HOME`: git reads nothing
// there it needs, and without it there is nothing of the home for it to read. A git answer then depends on the
// repository alone. Beside them it names safe.directory for each of the image's own checkouts the caller's gate inputs
// name (imageCheckouts), so git reads a checkout root laid read-only in the image in place, though a job runs as its
// own user and git refuses a repository another user owns.
//
// Either takes extra settings, appended last so they win, for a caller whose request names its own environment: a
// product's request keys every one of those itself.
//
// GitReadIn is git that only reads a repository's refs and objects, for a product's tree: a product a job finds in the
// runner's read-only shared cache was laid there by root, so git refuses it as another user's. GitReadIn names
// safe.directory for that repository alone (sharedProduct: under the shared cache root, apart from the job's writable
// layer, the root and the repository each root's and closed to group and other), and empties core.fsmonitor and
// core.hooksPath on its command line, so nothing the product's own configuration names runs. GitReadOn gives the same
// settings through one child process's environment, numbered with GitEnvironment's own, for a child (a test's node
// script) whose git reads a product.
package toolchain

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// GoSettings are the go env variables a product's key reads (build_cache's goSettings, each as goSetting keys it), and
// Environment passes each from the caller: the key asks go, under Environment, what each one resolves to.
var GoSettings = []string{
	"GOOS",
	"GOARCH",
	"GOAMD64",
	"GOARM64",
	"GOEXPERIMENT",
	"GOFLAGS",
	"GOWORK",
	"CGO_ENABLED",
	"CC",
	"CXX",
	"CGO_CFLAGS",
	"CGO_CPPFLAGS",
	"CGO_CXXFLAGS",
	"CGO_LDFLAGS",
	"GOTOOLCHAIN",
}

// goLocations are where go keeps and fetches things: passed, never keyed (the package doc says why).
var goLocations = []string{
	"GOCACHE",
	"GOMODCACHE",
	"GOPATH",
	"GOTMPDIR",
	"GOCACHEPROG",
	"GOPROXY",
	"GOSUMDB",
	"GONOSUMDB",
	"GONOSUMCHECK",
	"GONOPROXY",
	"GOPRIVATE",
	"GOINSECURE",
	"GOVCS",
	"GOAUTH",
}

// carried are the rest of what Environment passes from the caller (the package doc says why for each). `PATH` is
// Environment's own.
var carried = []string{
	"HOME",
	"XDG_CACHE_HOME",
	"XDG_CONFIG_HOME",
	"TMPDIR",
	"GOCOVERDIR",
	"PWD",
	"TZ",
	"DEVELOPER_DIR",
	"GOMAXPROCS",
	"GOGC",
	"GOMEMLIMIT",
	"HTTP_PROXY",
	"HTTPS_PROXY",
	"NO_PROXY",
	"ALL_PROXY",
	"http_proxy",
	"https_proxy",
	"no_proxy",
	"all_proxy",
	"SSL_CERT_FILE",
	"SSL_CERT_DIR",
}

// gocacheSettings is the prefix of the shared Go cache's own settings (go/command/adamic_go_cache_program), passed with
// `GOCACHEPROG`.
const gocacheSettings = "ADAMIC_GOCACHE_"

// fixed are the settings Environment gives every tool, whatever the caller had.
var fixed = []string{"GOENV=off", "ZERO_AR_DATE=1"}

// gitSettings are the settings GitEnvironment gives git's configuration through its environment, whatever the caller
// had, each a name and its value: the home's ignore and attribute files out of reach.
var gitSettings = [][2]string{{"core.excludesFile", os.DevNull}, {"core.attributesFile", os.DevNull}}

// imagePrefix is where the image's writer, go/progress/block_report/environment.sh, lays its trees on a box: root's
// own, and read-only.
const imagePrefix = "/opt/adamic-block/"

// imageCheckoutVariables name the gate inputs the image lays as checkouts a test's git reads: the TypeScript source,
// the cycle ledger's TypeScript and Prettier's fixtures.
var imageCheckoutVariables = []string{"ADAMIC_TYPESCRIPT_SOURCE", "ADAMIC_CYCLE_LEDGER_ROOT", "ADAMIC_CSS_FIXTURES"}

// sharedCacheVariable is the runner's read-only shared view of products, and writableLayerVariable the job's own layer
// over it, which every product the job makes is written to (go/compiler/build_cache/location's BuildCache and
// OutputDirectoryVariable): the first is that shared view only while the second names a directory.
const (
	sharedCacheVariable   = "ADAMIC_BUILD_CACHE_DIR"
	writableLayerVariable = "ADAMIC_BUILD_OUTPUT_DIR"
)

// readingCommands are the git commands GitReadIn runs, each reading only refs and objects, with the options of each it
// refuses: those that pass an object through a program the repository's configuration names (a textconv or filter
// driver). archive isn't one: it passes every file through the filters the tree's attributes name.
var readingCommands = map[string][]string{
	"cat-file":     {"--textconv", "--filters"},
	"for-each-ref": nil,
	"ls-tree":      nil,
	"rev-list":     nil,
	"rev-parse":    nil,
	"show-ref":     nil,
}

// Sandboxed is whether this process runs in a sandbox (ADAMIC_SANDBOX=1), where every tool and location must be
// declared: nothing falls back to `PATH` or the home directory.
func Sandboxed() bool {
	return os.Getenv("ADAMIC_SANDBOX") == "1"
}

// directories are the tools directory's places a tool is found, in env.sh's order, those that exist.
func directories() []string {
	tools := os.Getenv("ADAMIC_TOOLS")
	if tools == "" {
		return nil
	}
	var found []string
	for _, directory := range []string{filepath.Join(tools, "bin"), filepath.Join(tools, "go", "bin")} {
		if info, statError := os.Stat(directory); statError == nil && info.IsDir() {
			found = append(found, directory)
		}
	}
	return found
}

// Path is the program a build runs for name: name itself when it names a path, else the first of
// <ADAMIC_TOOLS>/bin/<name> and <ADAMIC_TOOLS>/go/bin/<name> that is executable, else (outside a sandbox) name on
// `PATH`. Under ADAMIC_SANDBOX=1 a tool not under ADAMIC_TOOLS is an error.
func Path(name string) (string, error) {
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		return name, nil
	}
	for _, directory := range directories() {
		if path, lookPathError := exec.LookPath(filepath.Join(directory, name)); lookPathError == nil {
			return path, nil
		}
	}
	if Sandboxed() {
		tools := os.Getenv("ADAMIC_TOOLS")
		if tools == "" {
			return "", fmt.Errorf(
				"%s: ADAMIC_SANDBOX=1 runs only tools under ADAMIC_TOOLS, and ADAMIC_TOOLS is unset",
				name,
			)
		}
		return "", fmt.Errorf(
			"%s: ADAMIC_SANDBOX=1 runs only tools under ADAMIC_TOOLS, and neither %s nor %s holds it",
			name,
			filepath.Join(tools, "bin"),
			filepath.Join(tools, "go", "bin"),
		)
	}
	return exec.LookPath(name)
}

// Command is exec.Command for the program Path resolves name to, with Environment. A name Path can't resolve runs as
// itself, so the command fails as it starts, with Path's error.
func Command(name string, arguments ...string) *exec.Cmd {
	path, pathError := Path(name)
	if pathError != nil {
		command := exec.Command(name, arguments...)
		command.Err = pathError
		return command
	}
	command := exec.Command(path, arguments...)
	command.Env = Environment()
	return command
}

// CommandContextIn is CommandIn with cancellation controlled by ctx. An empty
// directory keeps the caller's directory. Use child_guard to cancel the child group.
func CommandContextIn(callerContext context.Context, directory, name string, arguments ...string) *exec.Cmd {
	path, pathError := Path(name)
	if pathError != nil {
		path = name
	}
	command := exec.CommandContext(callerContext, path, arguments...)
	command.Err = pathError
	command.Env = Environment()
	if directory != "" {
		return in(directory, command)
	}
	return command
}

// GitCommand is Command for git, with GitEnvironment.
func GitCommand(arguments ...string) *exec.Cmd {
	command := Command("git", arguments...)
	if command.Err == nil {
		command.Env = GitEnvironment()
	}
	return command
}

// CommandIn is Command run in directory: its Dir, and PWD set to directory's absolute path, last, so it wins over the
// caller's, as exec.Cmd sets it for a command with no Env.
func CommandIn(directory, name string, arguments ...string) *exec.Cmd {
	return in(directory, Command(name, arguments...))
}

// GitCommandIn is GitCommand run in directory, as CommandIn runs one.
func GitCommandIn(directory string, arguments ...string) *exec.Cmd {
	return in(directory, GitCommand(arguments...))
}

// GitReadIn is git run in directory, cancelled by callerContext as CommandContextIn's is, to read a repository's refs
// and objects and nothing else (reading), with GitEnvironment and readArguments' settings. It names safe.directory for
// the repository only when that is a product in the runner's read-only shared cache (sharedProduct), so a product root
// laid there reads in place; anywhere else git's ownership check stands as it does for GitCommandIn. A command reading
// refuses fails as it starts, naming why, and names nothing.
func GitReadIn(callerContext context.Context, directory string, arguments ...string) *exec.Cmd {
	refusal := reading(arguments)
	product := ""
	if refusal == nil {
		product = sharedProduct(directory, os.Getenv, ownedByRoot)
	}
	command := CommandContextIn(callerContext, "", "git", readArguments(product, arguments)...)
	if command.Err == nil {
		command.Env = GitEnvironment()
		command.Err = refusal
	}
	return in(directory, command)
}

// reading says why arguments are no git command GitReadIn runs, or nil when they are: they must start with one of
// readingCommands and hold none of its refused options.
func reading(arguments []string) error {
	if len(arguments) == 0 {
		return fmt.Errorf("git read: no command, want one of %v", slices.Sorted(maps.Keys(readingCommands)))
	}
	refused, reads := readingCommands[arguments[0]]
	if !reads {
		return fmt.Errorf(
			"git read: %s reads more than refs and objects, want one of %v",
			arguments[0],
			slices.Sorted(maps.Keys(readingCommands)),
		)
	}
	for _, argument := range arguments[1:] {
		for _, option := range refused {
			if strings.HasPrefix(argument, option) {
				return fmt.Errorf("git read: %s %s can run a program the repository names", arguments[0], argument)
			}
		}
	}
	return nil
}

// readArguments are git's arguments for GitReadIn's: readSettings for product on the command line, where they win over
// the repository's own configuration, then arguments.
func readArguments(product string, arguments []string) []string {
	var read []string
	for _, setting := range readSettings(product) {
		read = append(read, "-c", setting[0]+"="+setting[1])
	}
	return append(read, arguments...)
}

// readSettings are the settings git reads a product with, each a name and its value: core.fsmonitor and
// core.hooksPath emptied, so git runs no monitor or hook the repository names, then safe.directory naming product when
// it isn't empty.
func readSettings(product string) [][2]string {
	settings := [][2]string{{"core.fsmonitor", ""}, {"core.hooksPath", ""}}
	if product != "" {
		settings = append(settings, [2]string{"safe.directory", product})
	}
	return settings
}

// GitReadOn gives command, a child process whose git reads the product at directory (a test's script handed the
// product), the git configuration GitReadIn's git reads it with, on that command's environment alone: no global or
// system configuration, gitSettings, a safe.directory for each of the image's checkouts, readSettings for the
// repository sharedProduct names at directory, all numbered as one list, and LC_ALL=C, appended to command.Environ().
// exec.Cmd keeps the last value of a name set twice, so these win over any GIT_CONFIG_COUNT, key or value the child
// would inherit, and a numbered entry past the count is one git never reads. The safe.directory is that repository's
// resolved path alone, never a pattern. Where sharedProduct names nothing, command is left as it was, so the child's
// git runs as it would have, its ownership check standing. Nothing is set in this process's own environment, which
// everything else it starts would inherit. Unlike GitReadIn it can't choose the commands the child's git runs, so it
// names a repository only as sharedProduct does: a tree root laid that no job could have written.
//
// Mutates: command the caller's, made for this one child and not yet started, its Env set here.
func GitReadOn(command *exec.Cmd, directory string) {
	gitReadOn(command, directory, os.Getenv, ownedByRoot)
}

// gitReadOn is GitReadOn with the environment read through lookup and root's ownership through owned, a test's to
// plant.
//
// Mutates: command as GitReadOn does.
func gitReadOn(command *exec.Cmd, directory string, lookup func(string) string, owned func(string, fs.FileInfo) bool) {
	environment := gitReadEnvironment(directory, lookup, owned)
	if environment == nil {
		return
	}
	command.Env = append(command.Environ(), environment...)
}

// gitReadEnvironment is the git configuration gitReadOn appends for the product at directory, or nil when
// sharedProduct, reading through lookup and owned, names none.
func gitReadEnvironment(directory string, lookup func(string) string, owned func(string, fs.FileInfo) bool) []string {
	product := sharedProduct(directory, lookup, owned)
	if product == "" {
		return nil
	}
	return gitConfiguration(imageCheckouts(imagePrefix, lookup), readSettings(product)...)
}

// sharedProduct is the repository git reads in directory, its links resolved as git compares safe.directory with it,
// when that repository is a product in the runner's read-only shared cache, and "" otherwise. The shared cache is
// ADAMIC_BUILD_CACHE_DIR, read through lookup, only while ADAMIC_BUILD_OUTPUT_DIR names the job's writable layer over
// it. The repository is directory, or the nearest directory above it holding a .git, as git finds it, and must lie
// under the resolved shared root, apart from the resolved writable layer (neither under the other). The root and the
// repository must each be a directory owned by root (owned, handed the resolved path, a test's to plant) that neither
// group nor other may write, so a product laid 0555 and one keeping build_cache's 0755 both read, each closed to every
// job. Anything else names nothing, so git's ownership check is lifted only for a tree root laid that no job could
// have written.
func sharedProduct(directory string, lookup func(string) string, owned func(string, fs.FileInfo) bool) string {
	cache, layer := lookup(sharedCacheVariable), lookup(writableLayerVariable)
	if cache == "" || layer == "" {
		return ""
	}
	cacheRoot, cacheError := resolved(cache)
	if cacheError != nil {
		return ""
	}
	cacheInformation, cacheStatError := os.Stat(cacheRoot)
	if cacheStatError != nil || !cacheInformation.IsDir() || !owned(cacheRoot, cacheInformation) ||
		cacheInformation.Mode().Perm()&0o022 != 0 {
		return ""
	}
	layerRoot, layerError := resolved(layer)
	if layerError != nil {
		return ""
	}
	repository, repositoryError := resolved(directory)
	if repositoryError != nil {
		return ""
	}
	for {
		if !within(cacheRoot, repository) {
			return ""
		}
		if _, gitError := os.Lstat(filepath.Join(repository, ".git")); gitError == nil {
			break
		}
		parent := filepath.Dir(repository)
		if parent == repository {
			return ""
		}
		repository = parent
	}
	if repository == layerRoot || within(layerRoot, repository) || within(repository, layerRoot) {
		return ""
	}
	information, statError := os.Stat(repository)
	if statError != nil || !information.IsDir() || !owned(repository, information) ||
		information.Mode().Perm()&0o022 != 0 {
		return ""
	}
	return repository
}

// resolved is path made absolute with its links resolved.
func resolved(path string) (string, error) {
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		return "", absolutePathError
	}
	return filepath.EvalSymlinks(absolute)
}

// within says path lies under root, both clean absolute paths, and isn't root itself. Nothing lies within the
// filesystem's root, whose clean spelling already ends in a separator, so a shared cache at / names nothing.
func within(root, path string) bool {
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

// ownedByRoot says root owns the file information describes, as its system's stat reports the owner. Its path is
// sharedProduct's to name, for a test's planted owner.
func ownedByRoot(_ string, information fs.FileInfo) bool {
	system, isStat := information.Sys().(*syscall.Stat_t)
	return isStat && system.Uid == 0
}

// in sets command's Dir to directory and its PWD to directory's absolute path, unless it failed to resolve.
//
// Mutates: command the command its caller has just made and holds alone, set here to run in directory.
func in(directory string, command *exec.Cmd) *exec.Cmd {
	command.Dir = directory
	if command.Err != nil {
		return command
	}
	absolute, absolutePathError := filepath.Abs(directory)
	if absolutePathError != nil {
		command.Err = absolutePathError
		return command
	}
	command.Env = append(command.Env, "PWD="+absolute)
	return command
}

// Environment is the environment a tool runs with: what the package doc lists, from the caller, the fixed settings,
// then extra.
func Environment(extra ...string) []string {
	environment := []string{"PATH=" + searchPath()}
	for _, setting := range os.Environ() {
		name, _, _ := strings.Cut(setting, "=")
		if slices.Contains(GoSettings, name) ||
			slices.Contains(goLocations, name) ||
			slices.Contains(carried, name) ||
			strings.HasPrefix(name, gocacheSettings) {
			environment = append(environment, setting)
		}
	}
	// The build's platform is the one go reads: what the caller passes, then extra's, which win.
	forC, forCPlusPlus := Compilers(append(slices.Clone(environment), extra...))
	for _, compiler := range []string{"CC=" + forC, "CXX=" + forCPlusPlus} {
		if name, _, _ := strings.Cut(compiler, "="); os.Getenv(name) == "" {
			environment = append(environment, compiler)
		}
	}
	environment = append(environment, fixed...)
	return append(environment, extra...)
}

// GitEnvironment is the environment git runs with: `PATH`, `TMPDIR` and DEVELOPER_DIR, git's configuration out of
// reach, then extra.
func GitEnvironment(extra ...string) []string {
	environment := []string{"PATH=" + searchPath()}
	for _, name := range []string{"TMPDIR", "DEVELOPER_DIR"} {
		if value, ok := os.LookupEnv(name); ok {
			environment = append(environment, name+"="+value)
		}
	}
	environment = append(environment, gitConfiguration(imageCheckouts(imagePrefix, os.Getenv))...)
	return append(environment, extra...)
}

// gitConfiguration is git's configuration as GitEnvironment gives it: no global or system configuration, gitSettings
// as numbered keys, then a safe.directory for each of checkouts, then extra, each a name and its value, and LC_ALL=C.
func gitConfiguration(checkouts []string, extra ...[2]string) []string {
	settings := slices.Clone(gitSettings)
	for _, checkout := range checkouts {
		settings = append(settings, [2]string{"safe.directory", checkout})
	}
	settings = append(settings, extra...)
	configuration := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(settings)),
	}
	for index, setting := range settings {
		configuration = append(
			configuration,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", index, setting[0]),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", index, setting[1]),
		)
	}
	return append(configuration, "LC_ALL=C")
}

// imageCheckouts are the exact paths of the image's checkouts that the gate inputs, read through lookup, name and git
// may read though root owns them: each a clean absolute path under prefix, the image's, to a directory no one may
// write, as the image's writer leaves every tree it lays. Each is named with its links resolved, since git compares
// safe.directory with the repository's path as it resolves it (go/command/steward/safe_directory), and the resolved
// path must lie under the resolved prefix too, so a link under the prefix to a tree elsewhere names nothing. A path
// anywhere else, one with a write bit, or one that isn't a directory names nothing, since git's ownership check is
// lifted only for a tree no job could have written.
func imageCheckouts(prefix string, lookup func(string) string) []string {
	resolvedPrefix, prefixError := filepath.EvalSymlinks(strings.TrimSuffix(prefix, "/"))
	if prefixError != nil {
		return nil
	}
	resolvedPrefix += "/"
	var checkouts []string
	for _, name := range imageCheckoutVariables {
		checkout := lookup(name)
		if checkout == "" || !filepath.IsAbs(checkout) || filepath.Clean(checkout) != checkout ||
			!strings.HasPrefix(checkout, prefix) {
			continue
		}
		resolved, resolveError := filepath.EvalSymlinks(checkout)
		if resolveError != nil || !strings.HasPrefix(resolved, resolvedPrefix) || slices.Contains(checkouts, resolved) {
			continue
		}
		information, statError := os.Stat(resolved)
		if statError != nil || !information.IsDir() || information.Mode().Perm()&0o222 != 0 {
			continue
		}
		checkouts = append(checkouts, resolved)
	}
	return checkouts
}

// searchPath is the caller's `PATH` with the tools directory's places first, each once.
func searchPath() string {
	first := directories()
	path := slices.Clone(first)
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if !slices.Contains(first, entry) {
			path = append(path, entry)
		}
	}
	return strings.Join(path, string(filepath.ListSeparator))
}
