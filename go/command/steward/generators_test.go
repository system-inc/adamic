package main

import (
	"bytes"
	"os"
	"path/filepath"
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
			{Name: "Generated", Phase: report.PhaseCheck, Run: func(stepContext *steward.Context) error {
				return checkDirectivesDeclared(stepContext, stepContext.WorkingDirectory)
			}},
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

// standinTables is a module of one package whose tests read the version its tables are for, the shape of an in-place
// generator's Check. Its name is a stand-in, as gate_fixture's project's is, so the package reads to the compiler
// census as no consumer of the compiler.
var standinTables = map[string]string{
	"go.mod": "module standin\n\ngo 1.22\n",
	"tables/tables.go": "package tables\n" +
		"\n" +
		"// Version is the Unicode version the tables are for.\n" +
		"const Version = \"17.0.0\"\n",
	"tables/tables_test.go": "package tables\n" +
		"\n" +
		"import \"testing\"\n" +
		"\n" +
		"func TestStandinTablesVersion(test *testing.T) {\n" +
		"\tif Version != \"17.0.0\" {\n" +
		"\t\ttest.Errorf(\"the tables are Unicode %s, want 17.0.0\", Version)\n" +
		"\t}\n" +
		"}\n" +
		"\n" +
		"func TestStandinTablesSkipped(test *testing.T) {\n" +
		"\ttest.Skip(\"judges nothing\")\n" +
		"}\n",
}

// standinTablesStep is a Generated step over one in-place generator of standinTables, judged by check.
func standinTablesStep(check packageTest) steward.Step {
	generator := goGenerated(
		"standin tables",
		goGenerateDirective{directory: "tables", command: "go run ./generate_tables"},
		[]string{"tables/tables.go"},
		check,
	)
	return steward.Step{
		Name:  "Generated",
		Phase: report.PhaseCheck,
		Run: func(stepContext *steward.Context) error {
			return steward.CheckGenerators(stepContext, []steward.Generator{generator})
		},
	}
}

// An in-place generator's Check passes only when its test ran and passed: a -run that matches no test, which go test
// answers with exit 0, fails the generator naming the test, and so does a test that skips, since neither judged the
// tables; a test that fails fails it by go test's exit, as before. Mutants: the Check runs without its RunTool, and
// the misspelled test passes; a skip reads as a pass, and the skipped test passes.
func TestAGeneratorsCheckPassesOnlyWhenItsTestRanAndPassed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made := gate_fixture.NewRepository(test)
		made.Commit(standinTables)
		for _, example := range []struct {
			check packageTest
			exit  int
			says  string
		}{
			{check: packageTest{directory: "tables", test: "TestStandinTablesVersion"}, exit: 0},
			{
				check: packageTest{directory: "tables", test: "TestStandinTablesVersoin"},
				exit:  1,
				says: "the check of the generator standin tables failed: go test ran no test named " +
					"TestStandinTablesVersoin in ./tables, and exited 0 having judged nothing; a test renamed, " +
					"misspelled or left out by a build constraint isn't run",
			},
			{
				check: packageTest{directory: "tables", test: "TestStandinTablesSkipped"},
				exit:  1,
				says: "the check of the generator standin tables failed: TestStandinTablesSkipped skipped in " +
					"./tables, and a test that skips judges nothing",
			},
		} {
			run := made.VerifyGiven(
				[]steward.Step{standinTablesStep(example.check)},
				gate_fixture.GoVariables(),
				given,
			)
			if run.ExitCode != example.exit {
				test.Errorf("%s: verify exited %d, want %d\n%s", example.check.test, run.ExitCode, example.exit,
					run.Said())
			}
			if example.says == "" {
				if len(run.Failures) != 0 {
					test.Errorf("%s: the failures are %v, want none\n%s", example.check.test, run.Failures, run.Said())
				}
				continue
			}
			if len(run.Failures) != 1 || run.Failures[0].Message != example.says {
				test.Errorf("%s: the failures are %v, want one saying %q\n%s", example.check.test, run.Failures,
					example.says, run.Said())
			}
		}
		made.Commit(map[string]string{
			"tables/tables.go": strings.Replace(standinTables["tables/tables.go"], "17.0.0", "16.0.0", 1),
		})
		run := made.VerifyGiven(
			[]steward.Step{standinTablesStep(packageTest{directory: "tables", test: "TestStandinTablesVersion"})},
			gate_fixture.GoVariables(),
			given,
		)
		want := "the check of the generator standin tables exited 1, so the tree isn't what it makes; run generate " +
			"to write its files again"
		if run.ExitCode != 1 || len(run.Failures) != 1 || run.Failures[0].Message != want {
			test.Errorf("over tables its test fails, verify exited %d with failures %v, want 1 and one saying %q\n%s",
				run.ExitCode, run.Failures, want, run.Said())
		}
	})
}

// standinCompilerInputs is a module shaped where the compiler inputs generator reads it: a package at
// go/compiler/compiler_inputs whose generate program writes its table in place, from -root, and whose
// TestLoweringIsWhatTheCompilerLinks fails when the table isn't what the program writes. table is what its Generate
// writes, and the tree's table holds held.
func standinCompilerInputs(table string, held string) map[string]string {
	return map[string]string{
		"go.mod": "module standin\n\ngo 1.22\n",
		"go/compiler/compiler_inputs/inputs.go": "package compiler_inputs\n" +
			"\n" +
			"//go:generate go run ./generate -root ../../..\n" +
			"\n" +
			"// Generate is the table the generator writes.\n" +
			"func Generate() []byte { return []byte(" + strconv.Quote(table) + ") }\n",
		"go/compiler/compiler_inputs/compilerinputs_table.go": held,
		"go/compiler/compiler_inputs/inputs_test.go": "package compiler_inputs\n" +
			"\n" +
			"import (\n" +
			"\t\"bytes\"\n" +
			"\t\"os\"\n" +
			"\t\"testing\"\n" +
			")\n" +
			"\n" +
			"func TestLoweringIsWhatTheCompilerLinks(test *testing.T) {\n" +
			"\tcommitted, readError := os.ReadFile(\"compilerinputs_table.go\")\n" +
			"\tif readError != nil || !bytes.Equal(committed, Generate()) {\n" +
			"\t\ttest.Fatal(\"compiler input table is stale\")\n" +
			"\t}\n" +
			"}\n",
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
			"\tflag.Parse()\n" +
			"\tpath := filepath.Join(*root, \"go/compiler/compiler_inputs/compilerinputs_table.go\")\n" +
			"\tif writeError := os.WriteFile(path, compiler_inputs.Generate(), 0o644); writeError != nil {\n" +
			"\t\tos.Exit(1)\n" +
			"\t}\n" +
			"}\n",
	}
}

// compilerInputsStep is a Generated step over the compiler inputs generator alone, as generatorsAt declares it.
func compilerInputsStep(test *testing.T) steward.Step {
	test.Helper()
	generators, generatorsError := generatorsAt(test.TempDir())
	if generatorsError != nil {
		test.Fatal(generatorsError)
	}
	index := slices.IndexFunc(generators, func(generator steward.Generator) bool {
		return generator.Name == compilerInputsGenerator
	})
	if index < 0 {
		test.Fatalf("generatorsAt declares no generator named %s", compilerInputsGenerator)
	}
	return steward.Step{
		Name:  "Generated",
		Phase: report.PhaseCheck,
		Run: func(stepContext *steward.Context) error {
			return steward.CheckGenerators(stepContext, generators[index:index+1])
		},
	}
}

// The compiler inputs generator is judged by the tree's own generator, never one compiled into steward, which is
// built from the base (J-arvmnn0: the base's compiler_inputs.Generate judged a candidate's table by the base's rules):
// over a tree whose table is what its generate program writes, verify passes; with the program changed to write
// another table and the table left as it was, the Generated step fails naming the generator; with the table written
// again as the changed program writes it, it passes. Mutant: the generator a Write calling the compiler_inputs.Generate
// steward links, red on the first tree, which holds no compiler for it to list.
func TestTheCompilerInputsAreJudgedByTheTreesOwnGenerator(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made := gate_fixture.NewRepository(test)
		const before = "package compiler_inputs\n\nvar table = \"before\"\n"
		const after = "package compiler_inputs\n\nvar table = \"after\"\n"
		for _, example := range []struct {
			name        string
			table, held string
			exit        int
			failureSays string
		}{
			{name: "the table its generator writes", table: before, held: before, exit: 0},
			{
				name:  "the generator changed and the table left as it was",
				table: after,
				held:  before,
				exit:  1,
				failureSays: "the check of the generator compiler inputs exited 1, so the tree isn't what it makes; " +
					"run generate to write its files again",
			},
			{name: "the table written again by the changed generator", table: after, held: after, exit: 0},
		} {
			made.Commit(standinCompilerInputs(example.table, example.held))
			run := made.VerifyGiven([]steward.Step{compilerInputsStep(test)}, gate_fixture.GoVariables(), given)
			if run.ExitCode != example.exit {
				test.Errorf("%s: verify exited %d, want %d\n%s", example.name, run.ExitCode, example.exit, run.Said())
			}
			saidOnce := len(run.Failures) == 1 && run.Failures[0].Message == example.failureSays
			switch {
			case example.failureSays == "" && len(run.Failures) != 0:
				test.Errorf("%s: the failures are %v, want none\n%s", example.name, run.Failures, run.Said())
			case example.failureSays != "" && !saidOnce:
				test.Errorf("%s: the failures are %v, want one saying %q\n%s", example.name, run.Failures,
					example.failureSays, run.Said())
			}
		}
	})
}
