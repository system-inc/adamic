package compiler_census

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// Compiler is the compiler's packages, by repository directory: what a compiler consumer depends on. A change to any
// of them selects every consumer. go/compiler/native_runtime is the C runtime every native program links, so a change
// to its C selects them too.
var Compiler = []string{
	"go/compiler/load",
	"go/compiler/lower",
	"go/compiler/native",
	"go/compiler/native_runtime",
	"go/compiler/javascript",
	"go/compiler/ir",
	"go/internal/flow",
	"go/command/adamic",
}

// The census's two kinds of evidence, as the gate tools' run.py reads them (compilerMarker and launchMarker): a
// reference to the compiler itself, and launching a process, which may run it. go/command/adamic is bounded at its name
// (CompilerReference's check below, since Go's regexp has no lookahead), so cohere's cmd/adamic_<name> harness
// commands are no reference to it.
var (
	compilerImport = regexp.MustCompile(
		`github\.com/system-inc/adamic/(?:go/compiler/(?:load|lower|native|javascript|ir)|go/internal/flow)` +
			`|oracle/node/adamic|ADAMIC_(?:BIN|BINARY)|"adamic"`,
	)
	compilerDriver = regexp.MustCompile(`go/command/adamic`)
	launch         = regexp.MustCompile(`"os/exec"|os\.StartProcess|syscall\.Exec`)
)

// CompilerReference is whether source names the compiler: one of compilerImport's forms, or go/command/adamic followed
// by anything but a letter, a digit, an underscore (go/command/adamic_gate, another command), a hyphen or a possessive
// (go/command/adamic's, in prose), so every launch spelling still names it: a quote, a backslash in a Go string holding
// generated source, a shell's ' and ;, a newline. run.py's compilerMarker reads it the same way (Adamic Loom's ruling
// on #ry3pfc6 and her must on #r2a9vd4), and so does Plan's launchers check, which refuses a declared launcher's file
// that names the compiler.
func CompilerReference(source []byte) bool {
	if compilerImport.Match(source) {
		return true
	}
	for _, found := range compilerDriver.FindAllIndex(source, -1) {
		rest := source[found[1]:]
		if len(rest) == 0 {
			return true
		}
		if !(nameByte(rest[0]) || rest[0] == '-' || possessive(rest)) {
			return true
		}
	}
	return false
}

// nameByte is whether `character` continues a name: a letter, a digit or an underscore.
func nameByte(character byte) bool {
	return character == '_' ||
		'0' <= character && character <= '9' ||
		'a' <= character && character <= 'z' ||
		'A' <= character && character <= 'Z'
}

// possessive is whether rest opens with 's ending a word, as run.py's 's\b reads it.
func possessive(rest []byte) bool {
	return len(rest) >= 2 && rest[0] == '\'' && rest[1] == 's' && (len(rest) == 2 || !nameByte(rest[2]))
}

// Platform is a goos and goarch a package is listed for, since a file whose build constraints leave it out of one
// platform's build leaves its directory out of that platform's packages.
type Platform struct {
	OperatingSystem string
	Architecture    string
}

// Platforms are where the gate's units run: the linux boxes of both architectures and the pool Mac's darwin leg. Map
// unites the census over each, so a package that is one on a Mac alone (go/performance/apple, whose only file builds
// for darwin) is a consumer of its own and not only of the package above it.
var Platforms = []Platform{
	{OperatingSystem: "linux", Architecture: "amd64"},
	{OperatingSystem: "linux", Architecture: "arm64"},
	{OperatingSystem: "darwin", Architecture: "arm64"},
}

// Dependencies is the compiler dependency census of the repository at root on platform, derived and never declared:
// each package with a tracked Go file that references the compiler or launches a process, and each of the compiler's
// own packages, depends on the whole of Compiler. A Go file belongs to its directory's package, or the nearest package
// above it (a testdata program is its package's), as platform's go list names packages. Launching a process counts
// because the process may be the compiler: a package that launches only other tools still depends on Compiler, which
// selects it more often than it needs and never less. Map unites it over Platforms into the "packages" of
// go/command/steward/policy/compiler-dependencies.json (#ng0ksed).
func Dependencies(root string, platform Platform) (map[string][]string, error) {
	packages, packageDirectoriesError := packageDirectories(root, platform)
	if packageDirectoriesError != nil {
		return nil, packageDirectoriesError
	}
	return dependenciesAmong(root, packages)
}

// dependenciesAmong is Dependencies with each file's owner found among packages, one platform's package directories.
func dependenciesAmong(root string, packages map[string]bool) (map[string][]string, error) {
	// tracked answers from git where root has .git, from the tree's manifest on a runner, whose source has none, and
	// from the steward's own listing of its read-only copy of a change (gate.JudgedRoot).
	entries, filesError := tracked.Files(root)
	if filesError != nil {
		return nil, fmt.Errorf("tracked files: %w", filesError)
	}
	consumers := map[string]bool{}
	for _, directory := range Compiler {
		consumers[directory] = true
	}
	for _, entry := range entries {
		name := entry.Path
		if entry.Submodule() || !strings.HasSuffix(name, ".go") {
			continue
		}
		owner := path.Dir(name)
		for owner != "." && !packages[owner] {
			owner = path.Dir(owner)
		}
		if owner == "." && !packages["."] || consumers[owner] {
			continue
		}
		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			return nil, readError
		}
		if CompilerReference(source) || launch.Match(source) {
			consumers[owner] = true
		}
	}
	dependencies := map[string][]string{}
	for directory := range consumers {
		dependencies[directory] = slices.Clone(Compiler)
	}
	return dependencies, nil
}

// packageDirectories is every package of the repository's own module on platform, by directory relative to root, as
// go list names them: a nested module's (cohere's) are its own, and testdata holds none. cgo is on for every platform,
// as a native build has it, so the listing is the same whichever machine asks: left to go, cgo is off for any
// platform but the machine's own, and a package whose files all import C would be one only where it was listed.
func packageDirectories(root string, platform Platform) (map[string]bool, error) {
	command := toolchain.CommandIn(root, "go", "list", "-e", "-f", "{{.Dir}}", "./...")
	// Appended last, so they win over the caller's own `GOOS` and `GOARCH`, which Environment passes.
	command.Env = append(
		command.Env,
		"GOOS="+platform.OperatingSystem,
		"GOARCH="+platform.Architecture,
		"CGO_ENABLED=1",
	)
	listing, outputError := output(command)
	if outputError != nil {
		return nil, fmt.Errorf("go list for %s/%s: %w", platform.OperatingSystem, platform.Architecture, outputError)
	}
	absolute, resolveSymlinksError := filepath.EvalSymlinks(root)
	if resolveSymlinksError != nil {
		return nil, resolveSymlinksError
	}
	directories := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(listing)), "\n") {
		if line == "" {
			continue
		}
		resolved, resolveSymlinksError := filepath.EvalSymlinks(line)
		if resolveSymlinksError != nil {
			return nil, resolveSymlinksError
		}
		relative, relativePathError := filepath.Rel(absolute, resolved)
		if relativePathError != nil {
			return nil, relativePathError
		}
		directories[filepath.ToSlash(relative)] = true
	}
	return directories, nil
}

// output is command's standard output, with its standard error in the error when it fails.
func output(command interface {
	Output() ([]byte, error)
}) ([]byte, error) {
	result, outputError := command.Output()
	if outputError != nil {
		var stderr []byte
		if exit, ok := outputError.(interface{ Stderr() []byte }); ok {
			stderr = exit.Stderr()
		}
		return nil, fmt.Errorf("%w: %s", outputError, bytes.TrimSpace(stderr))
	}
	return result, nil
}
