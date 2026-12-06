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

	"github.com/system-inc/adamic/internal/toolchain"
	"github.com/system-inc/adamic/internal/tracked"
)

// Compiler is the compiler's packages, by repository directory: what a compiler consumer depends on. A change to any
// of them selects every consumer. internal/native_runtime is the C runtime every native program links, so a change to
// its C selects them too.
var Compiler = []string{
	"internal/load",
	"internal/lower",
	"internal/native",
	"internal/native_runtime",
	"internal/javascript",
	"internal/ir",
	"internal/flow",
	"cmd/adamic",
}

// The census's two kinds of evidence, as the gate tools' run.py reads them (compilerMarker and launchMarker): a
// reference to the compiler itself, and launching a process, which may run it. cmd/adamic is bounded at its name
// (compilerReference's check below, since Go's regexp has no lookahead), so cohere's cmd/adamic_<name> harness
// commands are no reference to it.
var (
	compilerImport = regexp.MustCompile(
		`github\.com/system-inc/adamic/internal/(?:load|lower|native|javascript|ir|flow)|oracle/adamic|ADAMIC_(?:BIN|BINARY)|"adamic"`,
	)
	compilerDriver = regexp.MustCompile(`cmd/adamic`)
	launch         = regexp.MustCompile(`"os/exec"|os\.StartProcess|syscall\.Exec`)
)

// compilerReference is whether source names the compiler: one of compilerImport's forms, or cmd/adamic followed by
// anything but a letter, a digit, an underscore, a hyphen (cmd/adamic-gate, another command) or a possessive
// (cmd/adamic's, in prose), so every launch spelling still names it: a quote, a backslash in a Go string holding
// generated source, a shell's ' and ;, a newline. run.py's compilerMarker reads it the same way (Adamic Loom's ruling
// on #ry3pfc6 and her must on #r2a9vd4).
func compilerReference(source []byte) bool {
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

// Dependencies is the compiler dependency census of the repository at root, derived and never declared: each package
// with a tracked Go file that references the compiler or launches a process, and each of the compiler's own packages,
// depends on the whole of Compiler. A Go file belongs to its directory's package, or the nearest package above it (a
// testdata program is its package's). Launching a process counts because the process may be the compiler: a package
// that launches only other tools still depends on Compiler, which selects it more often than it needs and never less.
// The result is the "packages" of cloud/fast-gate/compiler-dependencies.json as it was hand-kept, where every entry
// named all of Compiler (79 on Oct 16), and readers take it in that file's place (#ng0ksed).
func Dependencies(root string) (map[string][]string, error) {
	packages, packageDirectoriesError := packageDirectories(root)
	if packageDirectoriesError != nil {
		return nil, packageDirectoriesError
	}
	// tracked answers from git where root has .git, and from the tree's manifest on a runner, whose source has none.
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
		if compilerReference(source) || launch.Match(source) {
			consumers[owner] = true
		}
	}
	dependencies := map[string][]string{}
	for directory := range consumers {
		dependencies[directory] = slices.Clone(Compiler)
	}
	return dependencies, nil
}

// packageDirectories is every package of the repository's own module, by directory relative to root, as go list
// names them: a nested module's (cohere's) are its own, and testdata holds none.
func packageDirectories(root string) (map[string]bool, error) {
	listing, outputError := output(toolchain.CommandIn(root, "go", "list", "-e", "-f", "{{.Dir}}", "./..."))
	if outputError != nil {
		return nil, fmt.Errorf("go list: %w", outputError)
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
