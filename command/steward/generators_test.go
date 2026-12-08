package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// writeTree writes each file under root, its path relative to root with forward slashes.
func writeTree(test *testing.T, root string, files map[string]string) {
	test.Helper()
	for path, content := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if makeDirectoryError := os.MkdirAll(filepath.Dir(full), 0o755); makeDirectoryError != nil {
			test.Fatal(makeDirectoryError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// The directives found are the ones go generate ./... runs from the root: every .go file of the root's module, tests
// included, and none in testdata, a hidden directory or another module.
func TestGoGenerateDirectivesIn(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{
		"go.mod":                   "module example.com/project\n",
		"root.go":                  "package project\n\n//go:generate go run ./at_root\n",
		"tables/tables.go":         "package tables\n\n// //go:generate in a comment is no directive\n//go:generate go run ./generate -root ../..\n//go:generateno space after it\n",
		"tables/tables_test.go":    "package tables\n\n//go:generate\tgo run ./from_a_test\n",
		"tables/notes.txt":         "//go:generate go run ./not_go\n",
		"tables/testdata/case.go":  "package testdata\n\n//go:generate go run ./in_testdata\n",
		".hidden/hidden.go":        "package hidden\n\n//go:generate go run ./hidden\n",
		"_underscore/skipped.go":   "package skipped\n\n//go:generate go run ./underscore\n",
		"submodule/go.mod":         "module example.com/submodule\n",
		"submodule/submodule.go":   "package submodule\n\n//go:generate go run ./another_module\n",
		"submodule/inner/inner.go": "package inner\n\n//go:generate go run ./under_another_module\n",
	})
	found, findError := goGenerateDirectivesIn(root)
	if findError != nil {
		test.Fatal(findError)
	}
	want := []foundDirective{
		{
			goGenerateDirective: goGenerateDirective{directory: ".", command: "go run ./at_root"},
			file:                "root.go",
			line:                3,
		},
		{
			goGenerateDirective: goGenerateDirective{directory: "tables", command: "go run ./generate -root ../.."},
			file:                "tables/tables.go",
			line:                4,
		},
		{
			goGenerateDirective: goGenerateDirective{directory: "tables", command: "go run ./from_a_test"},
			file:                "tables/tables_test.go",
			line:                3,
		},
	}
	if !slices.Equal(found, want) {
		test.Errorf("goGenerateDirectivesIn found\n%+v\nwant\n%+v", found, want)
	}
}

// The unicode tables owned are every file the glob TestGeneratedTablesVersion reads finds, tests left out, and the
// two the generator always writes even when the tree has lost them.
func TestUnicodeTablesAt(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{
		"internal/unicode_properties/tables.go":                     "",
		"internal/unicode_properties/tables_rgi_emoji_1.go":         "",
		"internal/unicode_properties/canonicalize_tables_legacy.go": "",
		"internal/unicode_properties/tables_test.go":                "",
		"internal/unicode_properties/unicodeproperties.go":          "",
	})
	owned, ownedError := unicodeTablesAt(root)
	if ownedError != nil {
		test.Fatal(ownedError)
	}
	want := []string{
		"internal/unicode_properties/canonicalize_tables.go",
		"internal/unicode_properties/canonicalize_tables_legacy.go",
		"internal/unicode_properties/tables.go",
		"internal/unicode_properties/tables_rgi_emoji_1.go",
	}
	if !slices.Equal(owned, want) {
		test.Errorf("unicodeTablesAt = %v, want %v", owned, want)
	}
}

// Every declared directive names one of the generators, and each in-place generator runs its own directive, word for
// word, in the directive's directory.
func TestEveryDirectiveNamesAGenerator(test *testing.T) {
	test.Parallel()
	generators, generatorsError := generatorsAt(test.TempDir())
	if generatorsError != nil {
		test.Fatal(generatorsError)
	}
	byName := map[string]steward.Generator{}
	for _, generator := range generators {
		byName[generator.Name] = generator
	}
	for directive, name := range goGenerateDirectives {
		generator, named := byName[name]
		if !named {
			test.Errorf(
				"the directive %q in %s names the generator %q, which isn't one",
				directive.command,
				directive.directory,
				name,
			)
			continue
		}
		if generator.InPlace == nil {
			continue
		}
		ran := strings.Join(append([]string{generator.InPlace.Name}, generator.InPlace.Arguments...), " ")
		if ran != directive.command || generator.InPlace.Directory != directive.directory {
			test.Errorf(
				"the generator %s runs %q in %s, and its directive is %q in %s",
				name,
				ran,
				generator.InPlace.Directory,
				directive.command,
				directive.directory,
			)
		}
	}
}

// A //go:generate line no generator runs fails the step with a GoGenerate finding on its line, and a declared
// directive the tree doesn't hold fails it too.
func TestUndeclaredDirectiveFailsTheStep(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{
		"go.mod":        "module example.com/project\n",
		"tables/new.go": "package tables\n\n//go:generate go run ./generate_new_tables\n",
	})
	project := steward.Project{
		Name: "adamic",
		Verify: &steward.Command{Steps: []steward.Step{
			{Name: "Generated", Phase: report.PhaseCheck, Run: checkDirectivesDeclared},
		}},
	}
	// The report goes to a file of its own, since on a log it is framed and can't be read as it is.
	reportPath := filepath.Join(test.TempDir(), "report.jsonl")
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	exitCode := steward.Run(project, []string{"verify", "--report", reportPath}, steward.Environment{
		StandardOutput:   &standardOutput,
		StandardError:    &standardError,
		Variables:        map[string]string{},
		WorkingDirectory: root,
		Now:              time.Now,
	})
	if exitCode != 1 {
		test.Errorf("verify exited %d, want 1\n%s\n%s", exitCode, standardOutput.String(), standardError.String())
	}
	reported, readError := os.ReadFile(reportPath)
	if readError != nil {
		test.Fatal(readError)
	}
	for _, want := range []string{`"GoGenerate"`, `"tables/new.go"`, "tables/new.go:3 go run ./generate_new_tables"} {
		if !bytes.Contains(reported, []byte(want)) {
			test.Errorf("the report holds no %s\n%s", want, reported)
		}
	}
	for _, want := range []string{
		"1 //go:generate line has no generator",
		"4 generators run a //go:generate line the tree no longer holds",
	} {
		if !strings.Contains(standardError.String(), want) {
			test.Errorf("standard error says no %q\n%s", want, standardError.String())
		}
	}
}
