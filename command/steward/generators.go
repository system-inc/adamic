package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/report"
	"github.com/system-inc/steward-go/steward"

	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
)

// Each generator's name, as its Failure and each of its Findings say it.
const (
	compilerInputsGenerator  = "compiler inputs"
	lintRegistryGenerator    = "lint registry"
	caseTablesGenerator      = "case tables"
	normalizeTablesGenerator = "normalize tables"
	unicodeTablesGenerator   = "unicode tables"
)

// The files and directories the generators write, relative to the root with forward slashes.
const (
	compilerInputsTable    = "internal/compiler_inputs/compilerinputs_table.go"
	lintDirectory          = "stage1/cohere/lint"
	unicodeTablesDirectory = "internal/unicode_properties"
)

// goGenerateDirective is one `//go:generate` line: the directory of the package it sits in, relative to the root with
// forward slashes, and its command as written after the directive.
type goGenerateDirective struct {
	directory string
	command   string
}

// The directives the in-place generators run, each in its package's directory as go generate runs it.
var (
	caseTablesDirective = goGenerateDirective{
		directory: "internal/native",
		command:   "go run ./generate_case_tables",
	}
	normalizeTablesDirective = goGenerateDirective{
		directory: "internal/native",
		command:   "go run ./generate_normalize_tables",
	}
	unicodeTablesDirective = goGenerateDirective{
		directory: unicodeTablesDirectory,
		command:   "go run ./generate_tables",
	}
)

// goGenerateDirectives are every `//go:generate` line the tree holds, each with the generator that writes what it
// writes, so generate leaves nothing a directive makes stale. The Generated step holds this list to the tree both
// ways: a directive no generator runs fails it, and so does a generator whose directive the tree no longer holds. The
// compiler inputs directive runs a command that only writes compiler_inputs.Generate's bytes, so its generator calls
// that function itself and runs no tool.
var goGenerateDirectives = map[goGenerateDirective]string{
	{directory: "internal/compiler_inputs", command: "go run ./generate -root ../.."}: compilerInputsGenerator,
	caseTablesDirective:      caseTablesGenerator,
	normalizeTablesDirective: normalizeTablesGenerator,
	unicodeTablesDirective:   unicodeTablesGenerator,
}

// packageTest is one test of one package, the Check of an in-place generator: it writes nothing, and fails when the
// files the generator writes are for another Unicode version than they should be. None reads their bytes whole.
type packageTest struct {
	directory string
	test      string
}

// caseTablesTest fails when case_tables.h or normalize_tables.h names another Unicode version than the Node the
// oracle runs, which is when either generator has to run again.
var caseTablesTest = packageTest{directory: "internal/native", test: "TestCaseTablesMatchNodesUnicode"}

// unicodeTablesTest fails when any of the generated tables doesn't open with generate_tables' header for cohere's
// Unicode version.
var unicodeTablesTest = packageTest{directory: unicodeTablesDirectory, test: "TestGeneratedTablesVersion"}

// generatorsAt are Adamic's generators, for the tree at root: generate writes each, and verify's Generated step
// judges each without writing. The generators that call Adamic's own Go write into the scratch directory they are
// handed. The `//go:generate` programs can write only in place, so each runs in its package's directory, its owned
// files are read back and the tree is put back, and verify judges each by its package's test instead.
func generatorsAt(root string) ([]steward.Generator, error) {
	unicodeTables, unicodeTablesError := unicodeTablesAt(root)
	if unicodeTablesError != nil {
		return nil, unicodeTablesError
	}
	return []steward.Generator{
		{
			Name:  compilerInputsGenerator,
			Owns:  []string{compilerInputsTable},
			Write: writeCompilerInputs,
			Rerun: "go run ./internal/compiler_inputs/generate",
		},
		{
			Name:  lintRegistryGenerator,
			Owns:  []string{lintDirectory + "/.generated/registry.go", lintDirectory + "/.generated/registry.ts"},
			Write: writeLintRegistry,
			Rerun: "go run ./cmd/lint-registry",
		},
		// Its Check reads the Unicode version case_tables.h names, not its bytes, so a hand edit passes verify until
		// the library judges an in-place writer by its bytes in a scratch copy (system_steward's #vtv0rzt).
		goGenerated(
			caseTablesGenerator,
			caseTablesDirective,
			[]string{"internal/native_runtime/c/case_tables.h"},
			caseTablesTest,
		),
		// Its Check reads the Unicode version normalize_tables.h names, not its bytes, so a hand edit passes verify
		// until the library judges an in-place writer by its bytes in a scratch copy (system_steward's #vtv0rzt).
		goGenerated(
			normalizeTablesGenerator,
			normalizeTablesDirective,
			[]string{"internal/native_runtime/c/normalize_tables.h"},
			caseTablesTest,
		),
		// Its Check reads each table's header line, not the tables, so a hand edit below the header passes verify
		// until the library judges an in-place writer by its bytes in a scratch copy (system_steward's #vtv0rzt).
		goGenerated(unicodeTablesGenerator, unicodeTablesDirective, unicodeTables, unicodeTablesTest),
	}, nil
}

// goGenerated is the generator that runs one `//go:generate` directive in place, in its package's directory as go
// generate runs it, judged in verify by check.
func goGenerated(name string, directive goGenerateDirective, owns []string, check packageTest) steward.Generator {
	words := strings.Fields(directive.command)
	return steward.Generator{
		Name:    name,
		Owns:    owns,
		InPlace: &steward.Tool{Name: words[0], Arguments: words[1:], Directory: directive.directory},
		Check: &steward.Tool{
			Name:      "go",
			Arguments: []string{"test", "./" + check.directory, "-run", "^" + check.test + "$", "-count=1"},
		},
		Rerun: "(cd " + directive.directory + " && " + directive.command + ")",
	}
}

// unicodeTablesAt are the files generate_tables writes, relative to root: tables.go, canonicalize_tables.go and every
// sibling it writes a table into, found by the glob TestGeneratedTablesVersion reads them by, so a table split into
// one more file is owned without a list to keep. tables.go and canonicalize_tables.go are owned even when the tree
// has lost them, since the generator always writes both.
func unicodeTablesAt(root string) ([]string, error) {
	matches, globError := filepath.Glob(filepath.Join(root, filepath.FromSlash(unicodeTablesDirectory), "*tables*.go"))
	if globError != nil {
		return nil, fmt.Errorf("listing the unicode tables: %w", globError)
	}
	owned := []string{unicodeTablesDirectory + "/tables.go", unicodeTablesDirectory + "/canonicalize_tables.go"}
	for _, match := range matches {
		name := filepath.Base(match)
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		owned = append(owned, unicodeTablesDirectory+"/"+name)
	}
	slices.Sort(owned)
	return slices.Compact(owned), nil
}

// writeCompilerInputs writes the compiler input table compiler_inputs.Generate derives from the tree, the bytes
// `go run ./internal/compiler_inputs/generate` writes in place.
func writeCompilerInputs(stepContext *steward.Context, output string) error {
	table, generateError := compiler_inputs.Generate(stepContext.WorkingDirectory)
	if generateError != nil {
		return fmt.Errorf("deriving the compiler inputs: %w", generateError)
	}
	return writeGeneratedFile(output, compilerInputsTable, table)
}

// writeLintRegistry writes the lint registry its rules' descriptors render, after the checks
// `go run ./cmd/lint-registry` makes: every descriptor reads, and every rule has a witness. registry.Generate is
// Discover and Render with a write into the tree it reads, so the two are called here and their bytes written into
// the scratch directory instead.
func writeLintRegistry(stepContext *steward.Context, output string) error {
	root := filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(lintDirectory))
	descriptors, discoverError := registry.Discover(root)
	if discoverError != nil {
		return fmt.Errorf("reading the lint rules' descriptors: %w", discoverError)
	}
	if witnessesError := registry.CheckWitnesses(root, descriptors); witnessesError != nil {
		return fmt.Errorf("checking the lint rules' witnesses: %w", witnessesError)
	}
	typescript, golang := registry.Render(descriptors)
	writeError := writeGeneratedFile(output, lintDirectory+"/.generated/registry.ts", typescript)
	if writeError != nil {
		return writeError
	}
	return writeGeneratedFile(output, lintDirectory+"/.generated/registry.go", golang)
}

// writeGeneratedFile writes one generated file under output, path relative to it with forward slashes.
func writeGeneratedFile(output string, path string, content []byte) error {
	full := filepath.Join(output, filepath.FromSlash(path))
	if makeDirectoryError := os.MkdirAll(filepath.Dir(full), 0o755); makeDirectoryError != nil {
		return fmt.Errorf("making the directory for %s: %w", path, makeDirectoryError)
	}
	if writeError := os.WriteFile(full, content, 0o644); writeError != nil {
		return fmt.Errorf("writing %s: %w", path, writeError)
	}
	return nil
}

// foundDirective is a `//go:generate` line found in the tree, with the file and line it is on.
type foundDirective struct {
	goGenerateDirective
	file string
	line uint64
}

// goGenerateDirectivesIn finds every `//go:generate` line go generate ./... would run from root, in the order the
// files and their lines come: every .go file of root's module, its tests' included. A directory go's tools skip is
// skipped (testdata, and a name starting with . or _), and so is one holding its own go.mod, which is another
// module, the cohere submodule among them.
func goGenerateDirectivesIn(root string) ([]foundDirective, error) {
	var found []foundDirective
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, entryError error) error {
		if entryError != nil {
			return entryError
		}
		if entry.IsDir() {
			if path == root {
				return nil
			}
			name := entry.Name()
			if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") ||
				strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, statError := os.Stat(filepath.Join(path, "go.mod")); statError == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		content, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		if !bytes.Contains(content, []byte("//go:generate")) {
			return nil
		}
		relative, relativeError := filepath.Rel(root, path)
		if relativeError != nil {
			return relativeError
		}
		file := filepath.ToSlash(relative)
		lineNumber := uint64(0)
		for line := range strings.Lines(string(content)) {
			lineNumber++
			// go generate reads a directive only at the start of a line, with a space or a tab after it.
			command, isDirective := strings.CutPrefix(line, "//go:generate")
			if !isDirective || command == "" || (command[0] != ' ' && command[0] != '\t') {
				continue
			}
			found = append(found, foundDirective{
				goGenerateDirective: goGenerateDirective{
					directory: filepath.ToSlash(filepath.Dir(relative)),
					command:   strings.TrimSpace(command),
				},
				file: file,
				line: lineNumber,
			})
		}
		return nil
	})
	if walkError != nil {
		return nil, fmt.Errorf("finding the tree's //go:generate lines: %w", walkError)
	}
	return found, nil
}

// checkDirectivesDeclared holds goGenerateDirectives to the tree: a `//go:generate` line no generator runs is a
// Finding with rule GoGenerate on its line, and a declared directive the tree no longer holds is named too, each
// recorded as the step's Failure, which leaves the generators still judged after it.
func checkDirectivesDeclared(stepContext *steward.Context) error {
	found, findError := goGenerateDirectivesIn(stepContext.WorkingDirectory)
	if findError != nil {
		return findError
	}
	var undeclared []string
	held := map[goGenerateDirective]bool{}
	for _, directive := range found {
		held[directive.goGenerateDirective] = true
		if _, declared := goGenerateDirectives[directive.goGenerateDirective]; declared {
			continue
		}
		undeclared = append(undeclared, fmt.Sprintf("%s:%d %s", directive.file, directive.line, directive.command))
		if findingError := stepContext.Finding(report.Finding{
			File:    new(directive.file),
			Line:    new(directive.line),
			Rule:    "GoGenerate",
			Message: "is a //go:generate line no generator runs, so generate would leave what it writes stale; give it one in command/steward/generators.go",
		}); findingError != nil {
			return findingError
		}
	}
	var gone []string
	for directive, generator := range goGenerateDirectives {
		if !held[directive] {
			gone = append(
				gone,
				fmt.Sprintf("%s: %s, run by the generator %s", directive.directory, directive.command, generator),
			)
		}
	}
	slices.Sort(gone)
	if len(undeclared) > 0 {
		if failureError := stepContext.Failure(report.Failure{
			Message: counted(len(undeclared), "//go:generate line has", "//go:generate lines have") +
				" no generator, so generate would leave what they write stale",
			Lines: undeclared,
		}); failureError != nil {
			return failureError
		}
	}
	if len(gone) > 0 {
		if failureError := stepContext.Failure(report.Failure{
			Message: counted(len(gone), "generator runs", "generators run") +
				" a //go:generate line the tree no longer holds; take each out of command/steward/generators.go" +
				" or put its line back",
			Lines: gone,
		}); failureError != nil {
			return failureError
		}
	}
	return nil
}

// counted is a count with the words that follow it, singular for one.
func counted(count int, one string, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, many)
}

// checkGeneratedDescription says what verify's Generated step checks.
const checkGeneratedDescription = "every generated file is what its generator makes, and every //go:generate line has a generator"

// checkGenerated is verify's Generated step: it judges every generator without writing into the tree, and holds the
// tree's `//go:generate` lines to the generators.
func checkGenerated(stepContext *steward.Context) error {
	generators, generatorsError := generatorsAt(stepContext.WorkingDirectory)
	if generatorsError != nil {
		return generatorsError
	}
	if directivesError := checkDirectivesDeclared(stepContext); directivesError != nil {
		return directivesError
	}
	return steward.CheckGenerators(stepContext, generators)
}

// generateDescription says what generate's Generated step does.
const generateDescription = "writes every generated file again, and fails naming each one whose bytes changed"

// generate is generate's Generated step: every generator writes its files into the tree, each file whose bytes
// changed is a Finding, and a `//go:generate` line no generator runs fails the step as it does verify's.
func generate(stepContext *steward.Context) error {
	generators, generatorsError := generatorsAt(stepContext.WorkingDirectory)
	if generatorsError != nil {
		return generatorsError
	}
	if directivesError := checkDirectivesDeclared(stepContext); directivesError != nil {
		return directivesError
	}
	return steward.RunGenerators(stepContext, generators)
}
