// Command adamic is the Adamic compiler, stage 0.
//
//	adamic types <file.a|file.ts>...        check and lower as build does, and print every declaration's proven type
//	adamic types --type-check-only <file>... a type check only, not a build check: print the types without lowering
//	adamic c <file.a|file.ts>               print the program as C
//	adamic js <file.a|file.ts>              print the program as JavaScript
//	adamic worker <entry.a> --out <dir>    generate a Cloudflare Worker
//	adamic build <file.a|file.ts> -o <out>  compile it to a native binary
//	adamic upgrade [<version>]              install the latest release, or that one, beside this and move the link
//	adamic --help | -h                      print the usage and the reference: exit codes, environment, tools
//	adamic --version                        name the commit, Go, clang and other adamics a bug report needs
//
// build --count makes a binary that counts its allocations, frees, retains and releases and writes
// them to stderr as it exits, for measuring what the memory model costs.
//
// c, js and build take --module-format commonjs-bundle to declare the program one bundled image of
// CommonJS modules, where every .ts module's __filename and __dirname are the image's
// (lower.ModuleFormat); esm, the default, declares an ES module.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/platform"
)

const usage = `usage:
  adamic types [--type-check-only] <file.a|file.ts>...
  adamic c <file.a|file.ts> [--module-format commonjs-bundle|esm] [--explain-checks]
  adamic worker <entry.a> --out <directory> [--wasm <name>[,<name>...]]
  adamic js <file.a|file.ts> [--module-format commonjs-bundle|esm] [--explain-checks]
  adamic build [--target wasm32-wasi] [--reactor] <file.a|file.ts> -o <out> [--count] [--debug] [--sanitize] [--tsgo <archive>] [--export <name>]... [--abi-json <path>] [--module-format commonjs-bundle|esm] [--explain-checks]
  adamic upgrade [<version>]
  adamic --help | -h
  adamic --version`

// buildOutputOrder is what a build whose -o <out> isn't where the grammar puts it prints in place of the usage: the
// order, and the form to copy. A mind who writes `build f.a --sanitize -o out` has every word right but the place of
// one, and the usage alone doesn't say which (#emdbhh1).
const buildOutputOrder = "adamic: build takes its file and -o <out> first, in that order, and its other flags after them: adamic build [--target wasm32-wasi] [--reactor] <file.a|file.ts> -o <out> [flags]"

func main() {
	os.Exit(run(os.Args[1:]))
}

// run is the command, returning its exit code: 0 on success, 1 when the program is refused or can't
// be compiled, 2 for a usage error, 4 when the compiler itself panicked. Usage asked for with --help is no error: it
// goes to stdout and exits 0, as --version does. platform.Missing alone exits 5.
func run(commandLine []string) (code int) {
	defer reportCompilerBug(&code, os.Stderr)
	// Explanation goes to stderr so C/JavaScript output remains usable.
	explain := false
	filtered := make([]string, 0, len(commandLine))
	for _, argument := range commandLine {
		if argument == "--explain-checks" {
			explain = true
		} else {
			filtered = append(filtered, argument)
		}
	}
	arguments := filtered
	if explain {
		if len(filtered) >= 2 && (filtered[0] == "c" || filtered[0] == "js") {
			path, format, refusal, ok := renderArguments(filtered[1:])
			if ok {
				return renderWithChecks(filtered[0], path, format)
			}
			if refusal != "" {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, refusal)
				return 2
			}
		}
		if len(filtered) > 0 && filtered[0] == "build" {
			arguments = append(filtered, "--explain-checks")
		} else {
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
	}
	switch {
	case len(arguments) == 1 && (arguments[0] == "--help" || arguments[0] == "-h"):
		if _, writeError := fmt.Println(usage + "\n\n" + reference); writeError != nil {
			return writeFailed("the usage", writeError)
		}
		return 0
	case len(arguments) == 1 && arguments[0] == "--version":
		if writeError := writeVersion(os.Stdout); writeError != nil {
			return writeFailed("the version", writeError)
		}
		return 0
	case (len(arguments) == 1 || len(arguments) == 2) && arguments[0] == "upgrade":
		return upgradeCommand(arguments[1:])
	case len(arguments) >= 2 && arguments[0] == "worker":
		return workerCommand(arguments[1:])
	case len(arguments) >= 3 && arguments[0] == "types" && arguments[1] == "--type-check-only":
		return types(arguments[2:], false)
	case len(arguments) >= 2 && arguments[0] == "types":
		return types(arguments[1:], true)
	case len(arguments) >= 2 && arguments[0] == "c":
		path, format, refusal, ok := renderArguments(arguments[1:])
		if refusal != "" {
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, refusal)
			return 2
		}
		if !ok {
			break
		}
		lowered, code := compileLibrary(path, false, false, format)
		if lowered == nil {
			return code
		}
		if native.UsesTsGo(lowered) {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic: tsgo requires a native build with --tsgo <archive>")
			return 1
		}
		if _, writeError := fmt.Print(native.C(lowered)); writeError != nil {
			return writeFailed("the C program", writeError)
		}
		return 0
	case len(arguments) >= 2 && arguments[0] == "js":
		path, format, refusal, ok := renderArguments(arguments[1:])
		if refusal != "" {
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, refusal)
			return 2
		}
		if !ok {
			break
		}
		lowered, code := compileLibrary(path, false, false, format)
		if lowered == nil {
			return code
		}
		if native.UsesTsGo(lowered) {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic: tsgo is an external native checker library; JavaScript is not supported")
			return 1
		}
		if _, writeError := fmt.Print(javascript.JavaScript(lowered)); writeError != nil {
			return writeFailed("the JavaScript program", writeError)
		}
		return 0
	case len(arguments) >= 7 &&
		arguments[0] == "build" &&
		arguments[1] == "--target" &&
		arguments[3] == "--reactor" &&
		arguments[5] == "-o":
		return build(
			arguments[4],
			arguments[6],
			append([]string{"--target", arguments[2], "--reactor"}, arguments[7:]...),
		)
	case len(arguments) >= 6 && arguments[0] == "build" && arguments[1] == "--target" && arguments[4] == "-o":
		return build(arguments[3], arguments[5], append([]string{"--target", arguments[2]}, arguments[6:]...))
	case len(arguments) >= 4 && arguments[0] == "build" && arguments[2] == "-o":
		return build(arguments[1], arguments[3], arguments[4:])
	}
	if buildOutputMisplaced(arguments) {
		// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
		fmt.Fprintln(os.Stderr, buildOutputOrder)
		return 2
	}
	// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
	fmt.Fprintln(os.Stderr, usage)
	return 2
}

// buildOutputMisplaced is whether a build run's switch didn't take holds -o with a value after it, so the words are
// there and only their order is wrong. A build missing -o, or ending on it, has no <out> to put anywhere, and stays a
// plain usage error.
func buildOutputMisplaced(arguments []string) bool {
	if len(arguments) == 0 || arguments[0] != "build" {
		return false
	}
	for index, argument := range arguments[1:] {
		if argument == "-o" && index+2 < len(arguments) {
			return true
		}
	}
	return false
}

// reportCompilerBug turns a panic on the command's goroutine into exit 4 with its stack. Unrecovered, Go
// exits 2, which a script reads as its own usage mistake rather than the compiler's. A panic on another
// goroutine, such as native's compiles, still ends the process with 2 (#4mwb9et).
//
// Mutates: code the deferring function's named exit code, which only a deferred recover can set after a panic
func reportCompilerBug(code *int, output io.Writer) {
	if failure := recover(); failure != nil {
		// Ignored: exit 4 already reports the compiler bug, and the output is the only place left to show its stack.
		fmt.Fprintf(output, "adamic: compiler bug: %v\n%s", failure, debug.Stack())
		*code = 4
	}
}

// writeFailed says on stderr that writing what, the command's product, to stdout failed, and returns exit 1 for it, so
// a run whose output never landed doesn't exit 0.
func writeFailed(what string, writeError error) int {
	// Ignored: exit 1 already reports the failed write, and stderr is the only place left to say why.
	fmt.Fprintf(os.Stderr, "adamic: writing %s: %v\n", what, writeError)
	return 1
}

// releaseVersion is the version a release build is stamped with, `0.7.<block>` for the Loom block it was built from,
// by `go build -ldflags "-X main.releaseVersion=<version>"`. A dev build leaves it empty. The release build reads the
// stamp back from the binary's --version before it ships, so a stamp that names a variable no longer here, which go
// build accepts in silence, fails the release rather than shipping unversioned.
var releaseVersion string

// releaseCommit is the commit a release build names, stamped beside releaseVersion by `-X main.releaseCommit=<sha>`. go
// build's own vcs.revision is empty wherever the tree's git isn't one it reads (a sealed build box's, an archive's),
// and a release that says `(unknown)` can't be traced to its block, so the release build names it outright.
var releaseCommit string

// writeVersion names what a bug report needs, a line each: the version and commit adamic was built from, the Go that
// built it, and the clang a native build would run, resolved by toolchain.Path as go/compiler/native's runtimeInputs
// resolves it. A clang that can't be found or run is its own line, never a failure, since a report is most wanted where
// the toolchain is broken. After them comes a line for each other adamic on the `PATH` (otherAdamics), so a report from
// a machine where an older adamic shadows the one installed says so. The lines are written in one write, whose error
// it returns.
func writeVersion(output io.Writer) error {
	information, ok := debug.ReadBuildInfo()
	commit := releaseCommit
	if commit == "" {
		commit = revision(information, ok)
	}
	var lines strings.Builder
	fmt.Fprintln(&lines, versionLine(releaseVersion, commit))
	fmt.Fprintf(&lines, "go %s\n", runtime.Version())
	fmt.Fprintln(&lines, clangVersion())
	for _, other := range otherAdamics(os.Getenv("PATH")) {
		fmt.Fprintln(&lines, other)
	}
	_, writeError := io.WriteString(output, lines.String())
	return writeError
}

// versionLine is --version's first line: `adamic <version> (<commit>)` in a release build, so the version is its
// second word, which an installer reads before it moves a link, and `adamic <commit>` in a dev build.
func versionLine(version string, commit string) string {
	if version == "" {
		return "adamic " + commit
	}
	return "adamic " + version + " (" + commit + ")"
}

// revision is the commit go build stamped, with (modified) when the tree had changes, or unknown when nothing was
// stamped (go run, go test, -buildvcs=false, or a source tree without its .git).
func revision(information *debug.BuildInfo, ok bool) string {
	if !ok {
		return "unknown"
	}
	commit, modified := "", false
	for _, setting := range information.Settings {
		switch setting.Key {
		case "vcs.revision":
			commit = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if commit == "" {
		return "unknown"
	}
	if modified {
		return commit + " (modified)"
	}
	return commit
}

// clangVersion is `clang <path>: <its --version's first line>`, or `clang: not found (<why>)`.
func clangVersion() string {
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		return fmt.Sprintf("clang: not found (%v)", pathError)
	}
	report, outputError := toolchain.Command(compiler, "--version").Output()
	if outputError != nil {
		return fmt.Sprintf("clang: not found (%v)", outputError)
	}
	first, _, _ := strings.Cut(string(report), "\n")
	return fmt.Sprintf("clang %s: %s", compiler, strings.TrimSpace(first))
}

// nodePackage is the directory before path's first node_modules directory, and the name of the innermost package
// path lies in, with its scope when it has one; found is false when path lies in no node_modules directory.
func nodePackage(path string) (root string, name string, found bool) {
	marker := string(filepath.Separator) + "node_modules" + string(filepath.Separator)
	first := strings.Index(path, marker)
	if first < 0 {
		return "", "", false
	}
	segments := strings.Split(path[strings.LastIndex(path, marker)+len(marker):], string(filepath.Separator))
	name = segments[0]
	if strings.HasPrefix(name, "@") && len(segments) > 1 {
		name += "/" + segments[1]
	}
	return path[:first], name, true
}

// npmLauncher is whether candidate, an adamic on the `PATH` resolved, is the launcher of the npm install running is the
// native binary of, both resolved. npm links `adamic` on the `PATH` to a node script in the adamic or
// @system-inc/adamic package, which runs the binary its platform package (@system-inc/adamic-linux-x64 and its
// siblings) holds, nested under the adamic package or hoisted beside it. The two are one install when they share the
// directory before their first node_modules directory, and the launcher names nothing of itself to the binary it runs.
func npmLauncher(candidate string, running string) bool {
	candidateRoot, candidatePackage, candidateFound := nodePackage(candidate)
	runningRoot, runningPackage, runningFound := nodePackage(running)
	return candidateFound && runningFound &&
		candidateRoot == runningRoot &&
		(candidatePackage == "adamic" || candidatePackage == "@system-inc/adamic") &&
		strings.HasPrefix(runningPackage, "@system-inc/adamic-")
}

// adamicOnPath is an adamic otherAdamics found on the `PATH` that isn't the running binary, at the path the `PATH`
// names it by, and whether it is the npm launcher that runs this one (npmLauncher).
type adamicOnPath struct {
	path     string
	launcher bool
}

// otherAdamics is a line for each adamic on path, a `PATH` list, that isn't the one running, in path's order:
// `also on PATH: <path>`, ending in ` (before this one)` when a shell would find it before this one, or
// `npm launcher on PATH: <path> (runs this one)` for the launcher of the npm install this one came from. An adamic is
// an executable regular file named adamic in one of path's directories, and this one's place on the `PATH` is the
// first whose resolved path is os.Executable's, or is its npm launcher; each resolved file is named once, at its first
// place. Empty entries and anything that can't be read are skipped, and a running binary that can't be found is one
// line saying why, never a failure: --version is most wanted where an install went wrong. Two adamics on one `PATH`
// are why an upgrade can seem to do nothing, since the shell keeps running the first (#yy228xp).
func otherAdamics(path string) []string {
	running, executableError := os.Executable()
	if executableError == nil {
		running, executableError = filepath.EvalSymlinks(running)
	}
	if executableError != nil {
		return []string{fmt.Sprintf("also on PATH: not looked for (%v)", executableError)}
	}
	var found []adamicOnPath
	named := map[string]bool{}
	// before is how many of found come before this one's place on the `PATH`, or -1 while it has none.
	before := -1
	for _, directory := range filepath.SplitList(path) {
		if directory == "" {
			continue
		}
		candidate := filepath.Join(directory, "adamic")
		information, statError := os.Stat(candidate)
		if statError != nil || !information.Mode().IsRegular() || information.Mode().Perm()&0o111 == 0 {
			continue
		}
		resolved, resolveError := filepath.EvalSymlinks(candidate)
		if resolveError != nil || named[resolved] {
			continue
		}
		if resolved == running {
			if before < 0 {
				before = len(found)
			}
			continue
		}
		named[resolved] = true
		launcher := npmLauncher(resolved, running)
		if launcher && before < 0 {
			before = len(found)
		}
		found = append(found, adamicOnPath{path: candidate, launcher: launcher})
	}
	lines := make([]string, 0, len(found))
	for index, adamic := range found {
		switch {
		case adamic.launcher:
			lines = append(lines, "npm launcher on PATH: "+adamic.path+" (runs this one)")
		case index < before:
			lines = append(lines, "also on PATH: "+adamic.path+" (before this one)")
		default:
			lines = append(lines, "also on PATH: "+adamic.path)
		}
	}
	return lines
}

// types checks the files as one program and prints every declaration's proven type. With lowered, the default, it
// first lowers each file the way build lowers it as its entry (compileLibrary, every post-lowering pass included, so
// the two checks are one road), since stage 0 lowers a program from one entry file, and prints nothing unless every
// one passes. So the cheap check refuses whatever the build refuses at lowering, in the build's words, and exits as
// the build does; it stops before C and clang (Adamic's ruling on #yjetvn9, #2ks2fwr). Every file is lowered, so one
// refusal doesn't hide the next. Without lowered, which --type-check-only asks for, it is a type check only, not a
// build check: tsc's own tree, which doesn't lower whole, is checked this way.
func types(paths []string, lowered bool) int {
	program, code := check(paths)
	if program == nil {
		return code
	}
	declarations := program.Declarations(context.Background())
	if lowered {
		refused := 0
		for _, path := range paths {
			if _, code := compileLibrary(path, false, false, lower.ModuleFormatEcmaScript); code != 0 {
				refused = max(refused, code)
			}
		}
		if refused != 0 {
			return refused
		}
	}
	for _, declaration := range declarations {
		if _, writeError := fmt.Printf(
			"%s:%d:%d: %s %s: %s\n",
			relative(declaration.File),
			declaration.Line,
			declaration.Column,
			declaration.Kind,
			declaration.Name,
			declaration.Type,
		); writeError != nil {
			return writeFailed("the types", writeError)
		}
	}
	return 0
}

// check loads a program, printing why when it can't. A nil program comes with the exit code.
func check(paths []string) (*load.Program, int) {
	return checkWithLoader(paths, load.Load)
}

func checkWithLoader(paths []string, loader func([]string) (*load.Program, error)) (*load.Program, int) {
	program, loaderError := loader(paths)
	if loaderError != nil {
		if compilerErrorExit(loaderError) == platform.MissingExitCode {
			// Ignored: exit 5 already reports the missing platform, and stderr is the only place left to say which.
			fmt.Fprintf(os.Stderr, "adamic: %v\n", loaderError)
			return nil, compilerErrorExit(loaderError)
		}
		var checkError *load.CheckError
		if errors.As(loaderError, &checkError) {
			for _, diagnostic := range checkError.Diagnostics {
				// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
				fmt.Fprintln(os.Stderr, relative(diagnostic))
			}
			return nil, 1
		}
		// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
		fmt.Fprintf(os.Stderr, "adamic: %v\n", loaderError)
		return nil, 1
	}
	return program, 0
}

// moduleFormats are the words --module-format takes, and the format each declares.
var moduleFormats = map[string]lower.ModuleFormat{
	"commonjs-bundle": lower.ModuleFormatCommonJsBundle,
	"esm":             lower.ModuleFormatEcmaScript,
}

// moduleFormatRefusals are words --module-format refuses by name, each with what it says in place of the usage: a
// word that reads as a format Adamic doesn't build is told what it isn't and what to write. Each is a usage error,
// exit 2. A plain commonjs would read as a CommonJS module a file each, whose __dirname Node gives each module of its
// own, where the declaration Adamic builds is one bundled image (Adamic's ruling on #0ta3dk9).
var moduleFormatRefusals = map[string]string{
	"commonjs": "adamic: --module-format commonjs is not a format Adamic builds: a CommonJS declaration is one bundled image, where every module's __filename and __dirname are the image's; use --module-format commonjs-bundle",
}

// renderArguments is what c and js take after their name: a file, and the format a
// `--module-format <format>` after it declares, an ES module when there's none. ok is false for
// anything else, a usage error; refusal is what to say for a format refused by name
// (moduleFormatRefusals), "" for any other.
func renderArguments(arguments []string) (string, lower.ModuleFormat, string, bool) {
	switch {
	case len(arguments) == 1:
		return arguments[0], lower.ModuleFormatEcmaScript, "", true
	case len(arguments) == 3 && arguments[1] == "--module-format":
		format, known := moduleFormats[arguments[2]]
		return arguments[0], format, moduleFormatRefusals[arguments[2]], known
	}
	return "", lower.ModuleFormatEcmaScript, "", false
}

// compile checks and lowers one program, as an ES module.
func compile(path string) (*ir.Program, int) {
	return compileLibrary(path, false, false, lower.ModuleFormatEcmaScript)
}

// loweringOptions is what every command lowers with: the environment's opt-ins, as lower.Lower reads
// them, debug, and the module format the command was given.
func loweringOptions(debug bool, format lower.ModuleFormat) lower.Options {
	return lower.Options{
		ProgramRegion:  programRegionRequested(),
		OwnershipQuery: os.Getenv("ADAMIC_OWNERSHIP_QUERY") == "1",
		Debug:          debug,
		ModuleFormat:   format,
	}
}

func compileLibrary(path string, tsgo, debug bool, format lower.ModuleFormat) (*ir.Program, int) {
	program, code := check([]string{path})
	if program == nil {
		return nil, code
	}
	if tsgo {
		program.EnableTsGo()
	}
	lowered, lowerWithOptionsError := lower.LowerWithOptions(
		context.Background(),
		program,
		loweringOptions(debug, format),
	)
	if lowerWithOptionsError != nil {
		// Ignored: the exit code below already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic: "+relative(lowerWithOptionsError.Error()))
		return nil, compilerErrorExit(lowerWithOptionsError)
	}
	return lowered, 0
}

// relative shortens a path under the working directory, so output reads the way the command was
// typed. Anything else passes through unchanged, so a text that starts with a prefix ("adamic: ") is
// never shortened: the prefix goes outside the call (#vr4g8tk).
func relative(text string) string {
	workingDirectory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return text
	}
	prefix := filepath.ToSlash(workingDirectory) + "/"
	if len(text) > len(prefix) && text[:len(prefix)] == prefix {
		return text[len(prefix):]
	}
	return text
}

// compilerErrorExit reserves 5 for the typed platform stop, never an error's text
// or a child process's exit code. Usage, machine and panic paths keep 2, 3 and 4.
func compilerErrorExit(sourceError error) int {
	var missing *platform.Missing
	if errors.As(sourceError, &missing) {
		return platform.MissingExitCode
	}
	return 1
}
