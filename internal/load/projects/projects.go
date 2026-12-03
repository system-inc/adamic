// Command projects writes the repository's two TypeScript projects, the ones cohere checks every Adamic program in:
// the root's tsconfig.json, the standalone project, and internal/load/projects/node/tsconfig.json, the Node one. Run it
// from the repository's root, after adding, moving or removing a program under the projects' include directories, or
// after changing what one imports:
//
//	go run ./internal/load/projects
//
// A program checks under Node's declarations exactly when Load gives its program Node's declarations, and Load decides
// that with one predicate, load.UsesNodeModules, over the program it builds first (internal/load/node_library.go). So
// the Node project's files are each source under the include directories whose own first program, load.Unchecked, the
// predicate answers yes for, asked file by file, never a pattern that could drift from it, and the root's project
// excludes those same files by name, so each source has one project. TestTheRootProjectsAreLoadsOwn holds both files to
// what this writes.
//
// The root is the standalone project itself, never a solution file of references alone: cohere's file mode (`cohere
// --fix <file>`, as stage1/cohere/markdownblocks' generators format their output) builds the nearest tsconfig.json
// whole and stops at one that holds no files (#kyq0pyn, blocks 3688 and 3709). Nor does the root reference the Node
// project, since a project with files of its own may only reference composite projects that emit, which Load's
// options aren't (TS6306, TS6310). cohere finds the Node project by its name, as it finds every tsconfig.json under the
// root, and gives each file to the nearest tsconfig that includes it (cohere's command/cohere/ownership.go).
//
// Each project carries the options Load sets (compilerOptions in internal/load/load.go) and the prelude Load roots:
// prelude.d.ts and its console, the standalone one or Node's (internal/load/source_fs.go). The Node project adds the
// pinned @types/node by its type root, the same bytes Load serves from the binary. Its paths start from its own
// directory, so each climbs back to the root first.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/internal/load"
)

// includes are the directories the standalone project includes, relative to the repository's root.
var includes = []string{"dedication", "internal/load/testdata", "internal/oracle/testdata", "stage1", "bench"}

// The prelude files, as the projects name them from the repository's root.
const (
	preludeFile        = "internal/load/prelude.d.ts"
	preludeConsoleFile = "internal/load/prelude_console.d.ts"
	preludeNodeFile    = "internal/load/prelude_node.d.ts"
)

// The two files this writes, relative to the repository's root, and the way from the Node project's directory back to
// the root, which the Node project's own paths start with.
const (
	rootFile   = "tsconfig.json"
	nodeFile   = "internal/load/projects/node/tsconfig.json"
	nodeToRoot = "../../../../"
)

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

// placement is where the include directories' sources check: under Node's declarations, the files whose own first
// program Load gives them, and the files Load refuses before it builds a program at all (an import of an Apple module
// it has no binding for, say), which have no Node view to match and so stay standalone, as every file was before the
// split. Each is sorted, by path from the repository's root.
type placement struct {
	node    []string
	refused []string
}

// place asks load.UsesNodeModules of load.Unchecked for each source alone, its imports and the prelude, as Load asks
// it of the program it builds first.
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
	failures := make([]error, len(all))
	next := make(chan int)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for index := range next {
				program, uncheckedError := load.Unchecked(
					[]string{filepath.Join(absolute, filepath.FromSlash(all[index]))},
				)
				if uncheckedError != nil {
					failures[index] = fmt.Errorf("%s: %w", all[index], uncheckedError)
					continue
				}
				node[index] = load.UsesNodeModules(program)
			}
		})
	}
	for index := range all {
		next <- index
	}
	close(next)
	workers.Wait()
	placed := placement{node: []string{}, refused: []string{}}
	for index, path := range all {
		if failures[index] != nil {
			placed.refused = append(placed.refused, failures[index].Error())
		} else if node[index] {
			placed.node = append(placed.node, path)
		}
	}
	return placed, nil
}

// render is the two files' bytes, by their names, for these Node sources, laid out as cohere formats them: a tsconfig
// defines a project, so cohere judges it rather than excluding it, and bytes in any other layout would be reformatted
// away from what TestTheRootProjectsAreLoadsOwn holds them to.
func render(nodeSources []string) (map[string][]byte, error) {
	root := project{
		CompilerOptions:  options(),
		SourceExtensions: []string{".a"},
		Files:            []string{preludeConsoleFile, preludeFile},
		Include:          includes,
		Exclude:          append([]string{"**/node_modules"}, nodeSources...),
	}
	nodeOptions := options()
	nodeOptions.TypeRoots = []string{nodeToRoot + "internal/load/node_types/node_modules/@types"}
	nodeOptions.Types = []string{"node"}
	nodeProject := project{
		CompilerOptions:  nodeOptions,
		SourceExtensions: []string{".a"},
		Files:            []string{},
	}
	for _, file := range append([]string{preludeNodeFile, preludeFile}, nodeSources...) {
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
	rendered, renderError := render(placed.node)
	if renderError != nil {
		return renderError
	}
	if createDirectoryError := os.MkdirAll(filepath.Dir(nodeFile), 0o755); createDirectoryError != nil {
		return createDirectoryError
	}
	for _, name := range []string{rootFile, nodeFile} {
		if writeError := os.WriteFile(name, rendered[name], 0o644); writeError != nil {
			return writeError
		}
	}
	for _, refusal := range placed.refused {
		if _, printError := fmt.Println(
			"projects: standalone, since Load builds it no program:",
			refusal,
		); printError != nil {
			return fmt.Errorf("reporting a standalone source: %w", printError)
		}
	}
	if _, printError := fmt.Printf(
		"projects: %d sources check under Node's declarations, in %s\n",
		len(placed.node),
		nodeFile,
	); printError != nil {
		return fmt.Errorf("reporting the sources placed: %w", printError)
	}
	return nil
}
