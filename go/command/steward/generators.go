package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// Each generator's name, the word a person types after `steward generate`, as its Failure and each of its Findings say
// it.
const (
	compilerInputsGenerator  = "compiler-inputs"
	caseTablesGenerator      = "case-tables"
	normalizeTablesGenerator = "normalize-tables"
	unicodeTablesGenerator   = "unicode-tables"
)

// The files and directories the generators write, relative to the root with forward slashes.
const (
	compilerInputsTable    = "go/compiler/compiler_inputs/compilerinputs_table.go"
	caseTablesHeader       = "go/compiler/native_runtime/c/case_tables.h"
	normalizeTablesHeader  = "go/compiler/native_runtime/c/normalize_tables.h"
	unicodeTablesDirectory = "go/internal/unicode_properties"
)

// goGenerateDirective is one `//go:generate` line: the directory of the package it sits in, relative to the root with
// forward slashes, and its command as written after the directive.
type goGenerateDirective struct {
	directory string
	command   string
}

// The directives the generators run, each in its package's directory as go generate runs it.
var (
	compilerInputsDirective = goGenerateDirective{
		directory: "go/compiler/compiler_inputs",
		command:   "go run ./generate -root ../../..",
	}
	caseTablesDirective = goGenerateDirective{
		directory: "go/compiler/native",
		command:   "go run ./generate_case_tables",
	}
	normalizeTablesDirective = goGenerateDirective{
		directory: "go/compiler/native",
		command:   "go run ./generate_normalize_tables",
	}
	unicodeTablesDirective = goGenerateDirective{
		directory: unicodeTablesDirectory,
		command:   "go run ./generate_tables",
	}
)

// goGenerateDirectives are every `//go:generate` line the tree holds, each with the generator that writes what it
// writes, so generate leaves nothing a directive makes stale. The GoGenerate step holds this list to the tree both
// ways: a directive no generator runs fails it, and so does a generator whose directive the tree no longer holds.
var goGenerateDirectives = map[goGenerateDirective]string{
	compilerInputsDirective:  compilerInputsGenerator,
	caseTablesDirective:      caseTablesGenerator,
	normalizeTablesDirective: normalizeTablesGenerator,
	unicodeTablesDirective:   unicodeTablesGenerator,
}

// outputFlag is the flag each generator program takes naming the file it writes, in place of the one it writes when
// go generate runs it.
const outputFlag = "-output"

// generators are Adamic's generators, each a `//go:generate` program of the tree. The library runs each on generate,
// writing what it answers, and on verify's Generated step, comparing what it answers with the tree byte for byte. A
// generator answers its files by running its own directive's program in the tree the step judges, the change's
// (gate.InJudgedTree), with outputFlag naming its standard output, or a scratch directory for the unicode
// tables' several files, so the program writes nothing in the tree and reads every source as the change holds it,
// submodules included. Each program is the change's own, run with go run in the tree under test, never a generator
// compiled into the steward (#xywf356's rule: J-arvmnn0, a generator the steward linked judged a change to how compiler
// inputs are derived by the old rules). Every input of every program is the tree's own, the Unicode files
// go/internal/unicode_data's, so nothing is fetched.
var generators = []steward.Generator{
	{
		Name:        compilerInputsGenerator,
		Description: "the compiler input table, " + compilerInputsTable + ", from the compiler's sources",
		Generate:    singleFile(compilerInputsDirective, compilerInputsTable),
	},
	{
		Name:        caseTablesGenerator,
		Description: "the case mapping tables, " + caseTablesHeader + ", from go/internal/unicode_data",
		Generate:    singleFile(caseTablesDirective, caseTablesHeader),
	},
	{
		Name:        normalizeTablesGenerator,
		Description: "the normalization tables, " + normalizeTablesHeader + ", from go/internal/unicode_data",
		Generate:    singleFile(normalizeTablesDirective, normalizeTablesHeader),
	},
	{
		Name: unicodeTablesGenerator,
		Description: "the v flag's properties of strings and the case folding tables, " + unicodeTablesDirectory +
			"/*tables*.go, from go/internal/unicode_data",
		Generate: unicodeTables,
	},
}

// standardOutputFile is the file a program writes to write its standard output, which outputFlag names for a
// generator whose program writes one file, so the step reads the file as the program's output, and a recorded run
// replays it.
const standardOutputFile = "/dev/stdout"

// singleFile is the Generate of a generator whose program writes one file, path: it runs directive's program in the
// judged tree with outputFlag naming its standard output (standardOutputFile), and answers what the program wrote
// there as path's content. A program that wrote nothing is a GeneratorFailure, since a generated file is never empty.
func singleFile(
	directive goGenerateDirective,
	path string,
) func(stepContext *steward.Context) (steward.Generated, error) {
	return func(stepContext *steward.Context) (steward.Generated, error) {
		var written bytes.Buffer
		if runError := runDirective(stepContext, directive, standardOutputFile, &written); runError != nil {
			return steward.Generated{}, runError
		}
		if written.Len() == 0 {
			return steward.Generated{}, &steward.GeneratorFailure{
				Message: fmt.Sprintf("%s wrote no %s", directive.command, path),
			}
		}
		return steward.Generated{Files: map[string][]byte{path: written.Bytes()}}, nil
	}
}

// unicodeTables is the unicode tables' Generate: generate_tables writes tables.go where outputFlag names it and every
// sibling table beside it, so each file it writes in a scratch directory of its own is answered under
// unicodeTablesDirectory, and each table the judged tree holds that it no longer writes is answered retired
// (unicodeTablesAt), so a table split into one file fewer leaves no stale file behind.
func unicodeTables(stepContext *steward.Context) (steward.Generated, error) {
	scratch, scratchError := os.MkdirTemp("", "steward-generated-")
	if scratchError != nil {
		return steward.Generated{}, fmt.Errorf("no scratch directory for the unicode tables: %w", scratchError)
	}
	defer removeGeneratedScratch(stepContext, scratch)
	output := filepath.Join(scratch, "tables.go")
	if runError := runDirective(stepContext, unicodeTablesDirective, output, nil); runError != nil {
		return steward.Generated{}, runError
	}
	entries, listError := os.ReadDir(scratch)
	if listError != nil {
		return steward.Generated{}, fmt.Errorf("the unicode tables written can't be listed: %w", listError)
	}
	made := steward.Generated{Files: map[string][]byte{}}
	for _, entry := range entries {
		content, readError := os.ReadFile(filepath.Join(scratch, entry.Name()))
		if readError != nil {
			return steward.Generated{}, readError
		}
		made.Files[unicodeTablesDirectory+"/"+entry.Name()] = content
	}
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return steward.Generated{}, rootError
	}
	held, heldError := unicodeTablesAt(root)
	if heldError != nil {
		return steward.Generated{}, heldError
	}
	for _, table := range held {
		if _, written := made.Files[table]; !written {
			made.Retired = append(made.Retired, table)
		}
	}
	return made, nil
}

// removeGeneratedScratch removes a generator's scratch directory, which the call that made it owns, so removing it
// removes nothing else. One that stays is said on the step's output, since a directory left in the temporary directory
// changes no file the generator answers.
func removeGeneratedScratch(stepContext *steward.Context, scratch string) {
	if removeError := os.RemoveAll(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "the generator's scratch %s stays: %v\n", scratch, removeError)
	}
}

// runDirective runs directive's program in its package's directory of the judged tree (gate.InJudgedTree), as go
// generate runs it there, with outputFlag naming output, a path outside the tree, and the gate's variables, its
// standard output to standardOutput when that isn't nil. A program that couldn't run, or exited other than 0, fails
// the generator with its own last words (steward.GeneratorFailure).
func runDirective(
	stepContext *steward.Context,
	directive goGenerateDirective,
	output string,
	standardOutput io.Writer,
) error {
	words := append(strings.Fields(directive.command), outputFlag, output)
	return gate.InJudgedTree(stepContext, func(string) error {
		ran, runError := stepContext.RunTool(steward.Tool{
			Name:           words[0],
			Arguments:      words[1:],
			Directory:      directive.directory,
			Variables:      gate.Variables(""),
			UnderTest:      true,
			StandardOutput: standardOutput,
		})
		if runError != nil {
			if stepContext.Err() != nil {
				return runError
			}
			return fmt.Errorf("%s couldn't run in %s: %w", directive.command, directive.directory, runError)
		}
		if ran.Failed() {
			return &steward.GeneratorFailure{
				Message: fmt.Sprintf("%s exited %d in %s", directive.command, ran.ExitCode, directive.directory),
				Lines:   ran.Lines(),
			}
		}
		return nil
	})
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

// checkDirectivesDeclared holds goGenerateDirectives to the tree at root: a `//go:generate` line no generator runs is a
// Finding with rule GoGenerate on its line, and a declared directive the tree no longer holds is named too, each
// recorded as the step's Failure, which leaves the generators still judged after it.
func checkDirectivesDeclared(stepContext *steward.Context, root string) error {
	found, findError := goGenerateDirectivesIn(root)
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
			Message: "is a //go:generate line no generator runs, so generate would leave what it writes stale; give it one in go/command/steward/generators.go",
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
				" a //go:generate line the tree no longer holds; take each out of go/command/steward/generators.go" +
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

// goGenerateName is the GoGenerate step's name. The library holds verify's Generated step, which judges every
// generator, so the tree's directives are held to the generators by a step of Adamic's own.
const goGenerateName = "GoGenerate"

// goGenerateDescription says what verify's GoGenerate step checks.
const goGenerateDescription = "every //go:generate line of the tree has a generator in " +
	"go/command/steward/generators.go, and every generator's line is still in the tree"

// checkGoGenerate is verify's GoGenerate step: it holds the judged tree's `//go:generate` lines to the generators
// (checkDirectivesDeclared), reading the change's tree (gate.JudgedRoot).
func checkGoGenerate(stepContext *steward.Context) error {
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return rootError
	}
	return checkDirectivesDeclared(stepContext, root)
}
