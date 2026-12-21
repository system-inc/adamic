package unit_key

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
)

// A listedPackage is one entry of `go list -deps -test -json ./...`: a package, or a test variant of one, or the
// generated main of a package's test binary.
type listedPackage struct {
	ImportPath        string
	Directory         string `json:"Dir"`
	Standard          bool
	ForTest           string
	Name              string
	GoFiles           []string
	CgoFiles          []string
	CFiles            []string
	CxxFiles          []string `json:"CXXFiles"`
	HFiles            []string
	SFiles            []string
	SysoFiles         []string
	EmbedFiles        []string
	IgnoredGoFiles    []string
	IgnoredOtherFiles []string
	TestGoFiles       []string
	XTestGoFiles      []string
	TestEmbedFiles    []string
	XTestEmbedFiles   []string
	Imports           []string
	Deps              []string
	Module            *listedModule
	Error             *listedError
	DepsErrors        []*listedError
}

// A listedModule is the module a listed package belongs to: its path, the version the build selects of it, what
// replaces it, its go.mod (a file in the tree, or in go's module cache) and whether it is one of the tree's own.
type listedModule struct {
	Path    string
	Version string
	Main    bool
	GoMod   string
	Replace *module_graph.Module
}

// A listedError is a package go couldn't load.
type listedError struct {
	Error string `json:"Err"`
}

// owner is the import path a package or variant's files are named by, its name without go's bracketed suffix.
func owner(importPath string) string {
	name, _, _ := strings.Cut(importPath, " ")
	return name
}

// ignoredFiles is a listed package's files its build constraints leave out: a file another build compiles, or one an
// edit to its constraint would compile in. A package's own ignored test files count, which are those of its test
// variants, P [P.test] and P_test [P.test]; a dependency's, which no test binary but its own compiles, never move a
// unit's key.
func ignoredFiles(listed *listedPackage) []string {
	name := owner(listed.ImportPath)
	ownTests := listed.ForTest != "" && (name == listed.ForTest || name == listed.ForTest+"_test")
	files := slices.Clone(listed.IgnoredOtherFiles)
	for _, file := range listed.IgnoredGoFiles {
		if ownTests || !strings.HasSuffix(file, "_test.go") {
			files = append(files, file)
		}
	}
	return files
}

// files are the files one listed package contributes to a closure, each by its name (its import path and the file's
// name there) to its absolute path. The generated main of a test binary and a standard package contribute none. A
// package's test files come in through its test variants, whose GoFiles hold them, and a package listed with its own
// test fields contributes none of those, since no test binary but its own compiles them.
func (listed *listedPackage) files() map[string]string {
	held := map[string]string{}
	if listed.Standard || listed.Directory == "" || strings.HasSuffix(owner(listed.ImportPath), ".test") {
		return held
	}
	name := owner(listed.ImportPath)
	for _, group := range [][]string{
		listed.GoFiles, listed.CgoFiles, listed.CFiles, listed.CxxFiles, listed.HFiles, listed.SFiles, listed.SysoFiles,
		listed.EmbedFiles, ignoredFiles(listed),
	} {
		for _, file := range group {
			held[name+"/"+filepath.ToSlash(file)] = filepath.Join(listed.Directory, file)
		}
	}
	return held
}

// testFiles are the _test.go files of a listed package's own directory, each by its name as files() gives them to its
// absolute path: its TestGoFiles and XTestGoFiles and the test files its build constraints leave out. A package's own
// test binary compiles them, and no other test binary does, but the go command reads every .go file of a directory it
// loads, for its package clause, its build constraints and its imports, so a consumer's build can fail on a test file
// of a dependency. The key holds them by bytes for that, though no consumer compiles or runs them.
func (listed *listedPackage) testFiles() map[string]string {
	held := map[string]string{}
	if listed.Standard || listed.Directory == "" || strings.HasSuffix(owner(listed.ImportPath), ".test") {
		return held
	}
	name := owner(listed.ImportPath)
	ignoredTests := []string{}
	for _, file := range listed.IgnoredGoFiles {
		if strings.HasSuffix(file, "_test.go") {
			ignoredTests = append(ignoredTests, file)
		}
	}
	for _, group := range [][]string{listed.TestGoFiles, listed.XTestGoFiles, ignoredTests} {
		for _, file := range group {
			held[name+"/"+filepath.ToSlash(file)] = filepath.Join(listed.Directory, file)
		}
	}
	return held
}

// compiledFiles are the Go files of a listed package that a build compiles, each as go lists it, from the package's
// directory: its GoFiles and CgoFiles, where a test variant holds its package's test files, and the Go files its build
// constraints leave out (ignoredFiles), which another build compiles. A Go file the package only embeds is none of
// them: it is bytes in the binary, never run there.
func (listed *listedPackage) compiledFiles() []string {
	var compiled []string
	for _, group := range [][]string{listed.GoFiles, listed.CgoFiles, ignoredFiles(listed)} {
		for _, file := range group {
			if strings.HasSuffix(file, ".go") {
				compiled = append(compiled, file)
			}
		}
	}
	return compiled
}

// closureFile is the one name a file of a listed package goes by whichever package lists it: its absolute path, as
// files() values it. A name by package and file can give one file two names: an external test file is p's when p
// embeds it and p_test's when the test variant p_test [p.test] compiles it. So whether a file is compiled is asked by
// its path.
func closureFile(listed *listedPackage, file string) string {
	return filepath.Join(listed.Directory, file)
}

// contributes says a listed package adds files to a closure: a package with a directory that isn't the standard
// library's and isn't a test binary's generated main.
func (listed *listedPackage) contributes() bool {
	return !listed.Standard && listed.Directory != "" && !strings.HasSuffix(owner(listed.ImportPath), ".test")
}
