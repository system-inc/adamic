// Command projects writes the repository's two TypeScript projects, the ones cohere checks every Adamic program in:
// the root's tsconfig.json, the standalone project, and internal/load/projects/node/tsconfig.json, the Node one, with
// the declaration files they include for Load's corrections. Run it from the repository's root, after adding, moving
// or removing a program under the projects' include directories, after changing what one imports, or after changing a
// correction of Load's:
//
//	go run ./internal/load/projects
//
// A program checks under Node's declarations exactly when Load gives its program Node's declarations, and Load decides
// that with one predicate, load.UsesNodeModules, over the program it builds first (internal/load/node_library.go). So
// the Node project's files are each source under the include directories whose own first program, load.Unchecked, the
// predicate answers yes for, asked file by file, never a pattern that could drift from it, and the root's project
// excludes those same files by name, so each source has one project. TestTheRootProjectsAreLoadsOwn holds the files to
// what this writes.
//
// A project declares the programs that are valid Adamic, so it leaves out each source Load's checker refuses alone (a
// fixture built to be refused, whose refusal the test that holds it proves), and each source whose program reaches
// Apple's bindings, which Load serves from the Mac's SDK and no project names a path to. Both are derived here, by
// asking load.Load of each source, and compared with the sources expected_diagnostics.json names, each with its cause:
// any difference is an error, so a newly refused program is added there by name and one Load now accepts is removed.
//
// Load corrects some published declarations before its checker reads them (internal/load/regexp_library.go and
// internal/load/host_axioms.json). Each correction that widens what a program may write is declared again here as an
// overload of the declaration it corrects, in regexp_library.d.ts beside this file and host_axioms.d.ts beside the
// Node project, so tsc in the projects accepts the programs Load's checker accepts.
//
// The root is the standalone project itself, never a solution file of references alone: cohere's file mode (`cohere
// --fix <file>`, as stage1/cohere/markdownblocks' generators format their output) builds the nearest tsconfig.json
// whole and stops at one that holds no files (#kyq0pyn, blocks 3688 and 3709). Nor does the root reference the Node
// project, since a project with files of its own may only reference composite projects that emit, which Load's
// options aren't (TS6306, TS6310). cohere finds the Node project by its name, as it finds every tsconfig.json under the
// root, and gives each file to the nearest tsconfig that includes it (cohere's command/cohere/ownership.go).
//
// Each project carries the options Load sets (compilerOptions in internal/load/load.go) and the prelude Load roots:
// prelude.d.ts and its console, the standalone one or Node's (internal/load/source_file_system.go). The Node project
// adds the pinned @types/node by its type root, the same bytes Load serves from the binary. Its paths start from its
// own directory, so each climbs back to the root first.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/platform"
)

// includes are the directories the standalone project includes, relative to the repository's root.
var includes = []string{"dedication", "internal/load/testdata", "internal/oracle/testdata", "stage1", "bench"}

// The prelude files, as the projects name them from the repository's root.
const (
	preludeFile        = "internal/load/prelude.d.ts"
	preludeConsoleFile = "internal/load/prelude_console.d.ts"
	preludeNodeFile    = "internal/load/prelude_node.d.ts"
)

// The files this writes, relative to the repository's root, and the way from the Node project's directory back to the
// root, which the Node project's own paths start with.
const (
	rootFile                     = "tsconfig.json"
	nodeFile                     = "internal/load/projects/node/tsconfig.json"
	regexpLibraryDeclarationFile = "internal/load/projects/regexp_library.d.ts"
	hostAxiomDeclarationFile     = "internal/load/projects/node/host_axioms.d.ts"
	nodeToRoot                   = "../../../../"
)

// generatedFiles is every file this writes, in the order it writes them.
var generatedFiles = []string{rootFile, nodeFile, regexpLibraryDeclarationFile, hostAxiomDeclarationFile}

// expectedFile names, by file, the sources the projects leave out and every diagnostic cohere reports in what they
// hold.
const expectedFile = "internal/load/projects/expected_diagnostics.json"

// nodeTypesDirectory is the pinned @types/node, the published files Load embeds and corrects.
const nodeTypesDirectory = "internal/load/node_types/node_modules/@types/node"

// compilerOptions is load.go's compilerOptions as a tsconfig spells it, field for field and in its order.
type compilerOptions struct {
	Strict                     bool     `json:"strict"`
	NoUncheckedIndexedAccess   bool     `json:"noUncheckedIndexedAccess"`
	ExactOptionalPropertyTypes bool     `json:"exactOptionalPropertyTypes"`
	ErasableSyntaxOnly         bool     `json:"erasableSyntaxOnly"`
	VerbatimModuleSyntax       bool     `json:"verbatimModuleSyntax"`
	AllowImportingTsExtensions bool     `json:"allowImportingTsExtensions"`
	NoEmit                     bool     `json:"noEmit"`
	Module                     string   `json:"module"`
	ModuleDetection            string   `json:"moduleDetection"`
	ModuleResolution           string   `json:"moduleResolution"`
	Target                     string   `json:"target"`
	Lib                        []string `json:"lib"`
	TypeRoots                  []string `json:"typeRoots,omitempty"`
	Types                      []string `json:"types"`
}

// project is one tsconfig: its options, `.a` read as TypeScript (cohere's TypeScript reads sourceExtensions, stock
// tools ignore it), and what it checks.
type project struct {
	CompilerOptions  compilerOptions `json:"compilerOptions"`
	SourceExtensions []string        `json:"sourceExtensions"`
	Files            []string        `json:"files"`
	Include          []string        `json:"include,omitempty"`
	Exclude          []string        `json:"exclude,omitempty"`
}

// options is the options every Adamic program is checked under, standalone.
func options() compilerOptions {
	return compilerOptions{
		Strict:                     true,
		NoUncheckedIndexedAccess:   true,
		ExactOptionalPropertyTypes: true,
		ErasableSyntaxOnly:         false,
		VerbatimModuleSyntax:       true,
		AllowImportingTsExtensions: true,
		NoEmit:                     true,
		Module:                     "esnext",
		ModuleDetection:            "force",
		ModuleResolution:           "bundler",
		Target:                     "es2024",
		Lib:                        []string{"es2024"},
		Types:                      []string{},
	}
}

// sources is every Adamic source under the include directories, the files Load takes as a program's entry (a .a file
// or a .ts file that isn't a declaration file), node_modules left out as tsconfig's default exclude leaves it, by path
// from the repository's root with forward slashes, sorted.
func sources(repository string) ([]string, error) {
	found := []string{}
	for _, include := range includes {
		walkError := filepath.WalkDir(filepath.Join(
			repository,
			include,
		), func(path string, entry fs.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			if entry.IsDir() {
				if entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".a") && (!strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".d.ts")) {
				return nil
			}
			relative, relativePathError := filepath.Rel(repository, path)
			if relativePathError != nil {
				return relativePathError
			}
			found = append(found, filepath.ToSlash(relative))
			return nil
		})
		if walkError != nil {
			return nil, walkError
		}
	}
	slices.Sort(found)
	return found, nil
}

// placement is where the include directories' sources check. node is the sources under Node's declarations, the files
// whose own first program Load gives them. refused is the sources Load's checker refuses alone, each with the codes it
// refuses it with, sorted and once each, and apple the sources whose programs reach Apple's bindings: the projects
// leave out both. unbuilt is each source Load refuses before it builds a program at all, for another reason than
// Apple's bindings, with that reason: it has no Node view to match, so it stays standalone. Each list is sorted, by
// path from the repository's root.
type placement struct {
	node    []string
	refused map[string][]string
	apple   []string
	unbuilt []string
}

// leftOut is every source the projects leave out, sorted.
func (placed placement) leftOut() []string {
	left := append(slices.Collect(maps.Keys(placed.refused)), placed.apple...)
	slices.Sort(left)
	return left
}

// place asks load.UsesNodeModules of load.Unchecked for each source alone, its imports and the prelude, as Load asks
// it of the program it builds first, and then load.Load for its checker's verdict.
func place(repository string) (placement, error) {
	all, sourcesError := sources(repository)
	if sourcesError != nil {
		return placement{}, sourcesError
	}
	absolute, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		return placement{}, absolutePathError
	}
	node := make([]bool, len(all))
	apple := make([]bool, len(all))
	codes := make([][]string, len(all))
	unbuilt := make([]error, len(all))
	failures := make([]error, len(all))
	next := make(chan int)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for index := range next {
				paths := []string{filepath.Join(absolute, filepath.FromSlash(all[index]))}
				program, uncheckedError := load.Unchecked(paths)
				// Load generates the Apple frameworks' bindings from the SDK only on a Mac (internal/load/apple.go) and
				// answers platform.Missing elsewhere; on a Mac the program holds the binding files themselves.
				var missing *platform.Missing
				switch {
				case errors.As(uncheckedError, &missing):
					apple[index] = true
				case uncheckedError != nil:
					unbuilt[index] = fmt.Errorf("%s: %w", all[index], uncheckedError)
				case slices.ContainsFunc(program.GetSourceFiles(), load.IsApple):
					apple[index] = true
				default:
					node[index] = load.UsesNodeModules(program)
					refusedCodes, loadError := checkerRefusal(paths)
					if loadError != nil {
						failures[index] = fmt.Errorf("%s: %w", all[index], loadError)
					}
					codes[index] = refusedCodes
				}
			}
		})
	}
	for index := range all {
		next <- index
	}
	close(next)
	workers.Wait()
	if failure := errors.Join(failures...); failure != nil {
		return placement{}, failure
	}
	placed := placement{node: []string{}, refused: map[string][]string{}, apple: []string{}, unbuilt: []string{}}
	for index, path := range all {
		switch {
		case apple[index]:
			placed.apple = append(placed.apple, path)
		case unbuilt[index] != nil:
			placed.unbuilt = append(placed.unbuilt, unbuilt[index].Error())
		case len(codes[index]) > 0:
			placed.refused[path] = codes[index]
		case node[index]:
			placed.node = append(placed.node, path)
		}
	}
	return placed, nil
}

// diagnosticCode is a diagnostic's code, on the first line of how Load writes it: file:line:column: error TS2345: ...
var diagnosticCode = regexp.MustCompile(`error (TS[0-9]+): `)

// checkerRefusal is the codes Load's checker refuses paths with, sorted and once each, and none when it accepts them.
// Any other error from Load is an error here: Load built the program's first view, so a failure past it is no verdict.
func checkerRefusal(paths []string) ([]string, error) {
	_, loadError := load.Load(paths)
	var checkError *load.CheckError
	if !errors.As(loadError, &checkError) {
		return nil, loadError
	}
	codes := []string{}
	for _, diagnostic := range checkError.Diagnostics {
		firstLine, _, _ := strings.Cut(diagnostic, "\n")
		match := diagnosticCode.FindStringSubmatch(firstLine)
		if match == nil {
			return nil, fmt.Errorf("a diagnostic with no code: %s", firstLine)
		}
		codes = append(codes, match[1])
	}
	slices.Sort(codes)
	return slices.Compact(codes), nil
}

// refusal is one code Load's checker refuses a source with on purpose, and why the source is built to be refused.
type refusal struct {
	File  string `json:"file"`
	Code  string `json:"code"`
	Cause string `json:"cause"`
}

// appleSource is a source whose program reaches Apple's bindings, and why that leaves it out of the projects.
type appleSource struct {
	File  string `json:"file"`
	Cause string `json:"cause"`
}

// expectedDiagnostic is a type diagnostic cohere reports in one of the root's projects, how many times in that file,
// and why it's expected.
type expectedDiagnostic struct {
	Project string `json:"project"`
	File    string `json:"file"`
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Cause   string `json:"cause"`
}

// expectations is expected_diagnostics.json: the sources the projects leave out, by name, and what cohere reports in
// the sources they hold.
type expectations struct {
	About       string               `json:"about"`
	Refused     []refusal            `json:"refused"`
	Apple       []appleSource        `json:"apple"`
	Diagnostics []expectedDiagnostic `json:"diagnostics"`
}

// readExpectations reads expected_diagnostics.json, refusing a field it doesn't know.
func readExpectations(repository string) (expectations, error) {
	data, readError := os.ReadFile(filepath.Join(repository, expectedFile))
	if readError != nil {
		return expectations{}, readError
	}
	var expected expectations
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&expected); decodeError != nil {
		return expectations{}, fmt.Errorf("%s: %w", expectedFile, decodeError)
	}
	return expected, nil
}

// unnamed is each way the sources Load leaves out and the ones expected_diagnostics.json names differ, a line each,
// sorted: a code Load's checker refuses a source with that no refused row names, a row whose code it doesn't refuse
// the source with, and a source reaching Apple's bindings that no apple row names, or one named that doesn't.
func unnamed(placed placement, expected expectations) []string {
	differences := []string{}
	derived := map[string]bool{}
	for file, codes := range placed.refused {
		for _, code := range codes {
			derived[file+" "+code] = true
		}
	}
	named := map[string]bool{}
	for _, row := range expected.Refused {
		named[row.File+" "+row.Code] = true
	}
	for key := range derived {
		if !named[key] {
			differences = append(differences, "Load's checker refuses "+key+", and no refused row names it")
		}
	}
	for key := range named {
		if !derived[key] {
			differences = append(differences, "a refused row names "+key+", and Load's checker doesn't refuse it so")
		}
	}
	namedApple := map[string]bool{}
	for _, row := range expected.Apple {
		namedApple[row.File] = true
		if !slices.Contains(placed.apple, row.File) {
			differences = append(
				differences,
				"an apple row names "+row.File+", and its program doesn't reach Apple's bindings",
			)
		}
	}
	for _, file := range placed.apple {
		if !namedApple[file] {
			differences = append(differences, file+"'s program reaches Apple's bindings, and no apple row names it")
		}
	}
	slices.Sort(differences)
	return differences
}

// render is the two tsconfigs' bytes, by their names, for this placement, laid out as cohere formats them: a tsconfig
// defines a project, so cohere judges it rather than excluding it, and bytes in any other layout would be reformatted
// away from what TestTheRootProjectsAreLoadsOwn holds them to.
func render(placed placement) (map[string][]byte, error) {
	excluded := append(slices.Clone(placed.node), placed.leftOut()...)
	slices.Sort(excluded)
	root := project{
		CompilerOptions:  options(),
		SourceExtensions: []string{".a"},
		Files:            []string{preludeConsoleFile, preludeFile, regexpLibraryDeclarationFile},
		Include:          includes,
		Exclude:          append([]string{"**/node_modules"}, excluded...),
	}
	nodeOptions := options()
	nodeOptions.TypeRoots = []string{nodeToRoot + "internal/load/node_types/node_modules/@types"}
	nodeOptions.Types = []string{"node"}
	nodeProject := project{
		CompilerOptions:  nodeOptions,
		SourceExtensions: []string{".a"},
		Files:            []string{},
	}
	for _, file := range append(
		[]string{preludeNodeFile, preludeFile, regexpLibraryDeclarationFile, hostAxiomDeclarationFile},
		placed.node...,
	) {
		nodeProject.Files = append(nodeProject.Files, nodeToRoot+file)
	}
	rendered := map[string][]byte{}
	for name, value := range map[string]project{rootFile: root, nodeFile: nodeProject} {
		formattedProject, formatError := formatted(value)
		if formatError != nil {
			return nil, fmt.Errorf("%s: %w", name, formatError)
		}
		rendered[name] = formattedProject
	}
	return rendered, nil
}

// generated is every file this writes, by its name: the tsconfigs for this placement and the declaration files.
func generated(repository string, placed placement) (map[string][]byte, error) {
	rendered, renderError := render(placed)
	if renderError != nil {
		return nil, renderError
	}
	library, libraryError := regexpLibraryDeclarations()
	if libraryError != nil {
		return nil, fmt.Errorf("%s: %w", regexpLibraryDeclarationFile, libraryError)
	}
	rendered[regexpLibraryDeclarationFile] = library
	host, hostError := hostAxiomDeclarations(repository)
	if hostError != nil {
		return nil, fmt.Errorf("%s: %w", hostAxiomDeclarationFile, hostError)
	}
	rendered[hostAxiomDeclarationFile] = host
	return rendered, nil
}

func main() {
	if runError := run(); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "projects:", runError)
		os.Exit(1)
	}
}

func run() error {
	placed, placeError := place(".")
	if placeError != nil {
		return placeError
	}
	expected, readError := readExpectations(".")
	if readError != nil {
		return readError
	}
	if differences := unnamed(placed, expected); len(differences) > 0 {
		return fmt.Errorf(
			"the sources the projects leave out differ from those %s names; name each with why, or remove it:\n%s",
			expectedFile,
			strings.Join(differences, "\n"),
		)
	}
	files, generateError := generated(".", placed)
	if generateError != nil {
		return generateError
	}
	if createDirectoryError := os.MkdirAll(filepath.Dir(nodeFile), 0o755); createDirectoryError != nil {
		return createDirectoryError
	}
	for _, name := range generatedFiles {
		if writeError := os.WriteFile(name, files[name], 0o644); writeError != nil {
			return writeError
		}
	}
	for _, reason := range placed.unbuilt {
		if _, printError := fmt.Println(
			"projects: standalone, since Load builds it no program:",
			reason,
		); printError != nil {
			return fmt.Errorf("reporting a standalone source: %w", printError)
		}
	}
	if _, printError := fmt.Printf(
		"projects: %d sources check under Node's declarations, in %s; %d left out, as %s names them\n",
		len(placed.node),
		nodeFile,
		len(placed.leftOut()),
		expectedFile,
	); printError != nil {
		return fmt.Errorf("reporting the sources placed: %w", printError)
	}
	return nil
}
