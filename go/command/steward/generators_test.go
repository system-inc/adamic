package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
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
		"tables/tables.go":         "package tables\n\n// //go:generate in a comment is no directive\n//go:generate go run ./generate -root ../../..\n//go:generateno space after it\n",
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
			goGenerateDirective: goGenerateDirective{directory: "tables", command: "go run ./generate -root ../../.."},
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
		"go/internal/unicode_properties/tables.go":                     "",
		"go/internal/unicode_properties/tables_rgi_emoji_1.go":         "",
		"go/internal/unicode_properties/canonicalize_tables_legacy.go": "",
		"go/internal/unicode_properties/tables_test.go":                "",
		"go/internal/unicode_properties/unicodeproperties.go":          "",
	})
	owned, ownedError := unicodeTablesAt(root)
	if ownedError != nil {
		test.Fatal(ownedError)
	}
	want := []string{
		"go/internal/unicode_properties/canonicalize_tables.go",
		"go/internal/unicode_properties/canonicalize_tables_legacy.go",
		"go/internal/unicode_properties/tables.go",
		"go/internal/unicode_properties/tables_rgi_emoji_1.go",
	}
	if !slices.Equal(owned, want) {
		test.Errorf("unicodeTablesAt = %v, want %v", owned, want)
	}
}

// generatorWord is a generator's name as the library takes it: small letters and digits joined by single dashes.
var generatorWord = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Every declared directive names one of the generators, each generator is named by one directive, each name is a word
// the library takes, and every generator answers its files through Generate, running its own directive's program
// (runDirective). Mutant: a generator dropped from generators, and its directive names none.
func TestEveryDirectiveNamesAGenerator(test *testing.T) {
	test.Parallel()
	byName := map[string]steward.Generator{}
	for _, generator := range generators {
		byName[generator.Name] = generator
		if !generatorWord.MatchString(generator.Name) {
			test.Errorf("the generator %q isn't a word the library takes", generator.Name)
		}
		if generator.Generate == nil || generator.InPlace != nil || generator.Write != nil {
			test.Errorf("the generator %s answers its files other than through Generate", generator.Name)
		}
	}
	named := map[string]bool{}
	for directive, name := range goGenerateDirectives {
		named[name] = true
		if _, held := byName[name]; !held {
			test.Errorf(
				"the directive %q in %s names the generator %q, which isn't one",
				directive.command,
				directive.directory,
				name,
			)
		}
	}
	for name := range byName {
		if !named[name] {
			test.Errorf("the generator %s runs no directive", name)
		}
	}
}

// A //go:generate line no generator runs fails the GoGenerate step with a finding on its line, and a declared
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
			{Name: goGenerateName, Phase: report.PhaseCheck, Run: checkGoGenerate},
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

// standinCompilerInputs is a module shaped where the compiler inputs generator reads it: a package at
// go/compiler/compiler_inputs whose generate program writes its table from -root, in place or where -output names.
// table is what its Generate writes, and the tree's table holds held.
func standinCompilerInputs(table string, held string) map[string]string {
	return map[string]string{
		"go.mod": "module standin\n\ngo 1.22\n",
		"go/compiler/compiler_inputs/inputs.go": "package compiler_inputs\n" +
			"\n" +
			"//go:generate go run ./generate -root ../../..\n" +
			"\n" +
			"// Generate is the table the generator writes.\n" +
			"func Generate() []byte { return []byte(" + strconv.Quote(table) + ") }\n",
		compilerInputsTable: held,
		"go/compiler/compiler_inputs/generate/main.go": "package main\n" +
			"\n" +
			"import (\n" +
			"\t\"flag\"\n" +
			"\t\"os\"\n" +
			"\t\"path/filepath\"\n" +
			"\n" +
			"\t\"standin/go/compiler/compiler_inputs\"\n" +
			")\n" +
			"\n" +
			"func main() {\n" +
			"\troot := flag.String(\"root\", \".\", \"repository root\")\n" +
			"\toutput := flag.String(\"output\", \"\", \"where to write the table\")\n" +
			"\tflag.Parse()\n" +
			"\tpath := *output\n" +
			"\tif path == \"\" {\n" +
			"\t\tpath = filepath.Join(*root, \"go/compiler/compiler_inputs/compilerinputs_table.go\")\n" +
			"\t}\n" +
			"\tif writeError := os.WriteFile(path, compiler_inputs.Generate(), 0o644); writeError != nil {\n" +
			"\t\tos.Exit(1)\n" +
			"\t}\n" +
			"}\n",
	}
}

// compilerInputsGenerators is the compiler inputs generator alone, as generators declares it.
func compilerInputsGenerators(test *testing.T) []steward.Generator {
	test.Helper()
	index := slices.IndexFunc(generators, func(generator steward.Generator) bool {
		return generator.Name == compilerInputsGenerator
	})
	if index < 0 {
		test.Fatalf("generators declares no generator named %s", compilerInputsGenerator)
	}
	return generators[index : index+1]
}

// The compiler inputs generator is the change's own program, run with go run in the tree under test, never one compiled
// into the steward (#xywf356's rule, J-arvmnn0: a generator the steward linked judged a change to how compiler inputs
// are derived by the old rules): over a tree whose table is what its generate program writes, verify's Generated step
// passes; with the program changed to write another table and the table left as it was, it fails naming the
// generator; with the table written again as the changed program writes it, it passes. Mutant: the generator a
// Generate calling the compiler_inputs.Generate steward links, red on the first tree, which holds no compiler for it to
// list.
func TestTheCompilerInputsAreJudgedByTheTreesOwnGenerator(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools, Generators: compilerInputsGenerators(test)}
		made := gate_fixture.NewRepository(test)
		const before = "package compiler_inputs\n\nvar table = \"before\"\n"
		const after = "package compiler_inputs\n\nvar table = \"after\"\n"
		for _, example := range []struct {
			name        string
			table, held string
			exit        int
			failureSays []string
		}{
			{name: "the table its generator writes", table: before, held: before, exit: 0},
			{
				name:        "the generator changed and the table left as it was",
				table:       after,
				held:        before,
				exit:        1,
				failureSays: []string{"drifted from what", "generate " + compilerInputsGenerator},
			},
			{name: "the table written again by the changed generator", table: after, held: after, exit: 0},
		} {
			made.Commit(standinCompilerInputs(example.table, example.held))
			run := made.VerifyGiven([]steward.Step{passes}, gate_fixture.GoVariables(), given)
			if run.ExitCode != example.exit {
				test.Errorf("%s: verify exited %d, want %d\n%s", example.name, run.ExitCode, example.exit, run.Said())
			}
			switch {
			case len(example.failureSays) == 0 && len(run.Failures) != 0:
				test.Errorf("%s: the failures are %v, want none\n%s", example.name, run.Failures, run.Said())
			case len(example.failureSays) != 0 && len(run.Failures) != 1:
				test.Errorf("%s: the failures are %v, want one\n%s", example.name, run.Failures, run.Said())
			case len(example.failureSays) != 0:
				for _, words := range example.failureSays {
					if !strings.Contains(run.Failures[0].Message, words) {
						test.Errorf("%s: the failure says %q, want it to say %q\n%s", example.name,
							run.Failures[0].Message, words, run.Said())
					}
				}
			}
		}
	})
}

// passes is a step that judges and passes, so a run whose own steps would otherwise judge nothing ends Passed.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}
