package typescript_printer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"
)

func expressionGateShard(test *testing.T, number int) {
	test.Helper()
	if expressionGateProofEnabled() {
		expressionGateProofShard(test, number)
		return
	}
	if !expressionSelection(test, oracles.ExpressionsAgainstGoAndPrettierShards)[number] {
		test.Skip("assigned to another box")
	}
	setup := time.Now()
	units := oracles.ExpressionGateUnitsOnce(test)
	plan, answers := units.Plan, units.Answers
	library := os.Getenv("ADAMIC_TS_PRETTIER")
	if library == "" {
		test.Skip("set ADAMIC_TS_PRETTIER to prettier@3.9.6")
	}
	products := printerGateFamilyProducts(test, "expressions")
	port := products.source
	script, absolutePathError := filepath.Abs("testdata/expressions.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	var shard oracles.CorpusShard
	var directory string
	var npmAnswers []byte
	if number < len(plan.Shards) {
		shard = units.Unit(test, number)
		// npm Prettier never reads Adamic's output: a shard's answers are its own over the shard's cases, so they are a
		// product built ahead (TestProduct_TsPrinterExpressionsNpm_), as statements' are, and the shard compares their
		// bytes as it compared the live run.
		var readError error
		libraryHash := oracles.StatementDirectoryHash(test, library)
		npmAnswers, readError = os.ReadFile(
			filepath.Join(oracles.ExpressionLibraryOracle(test, number, shard, libraryHash, library), "answers.txt"),
		)
		if readError != nil {
			test.Fatal(readError)
		}
	} else {
		directory = units.Gaps(test)
	}
	test.Logf("setup: %.3fs", time.Since(setup).Seconds())
	timeoutContext, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	started := time.Now()
	defer func() { test.Logf("own work: %.3fs", time.Since(started).Seconds()) }()
	runCommand := func(environment []string, name string, arguments ...string) oracles.Run {
		return tscAgreementExecute(test, timeoutContext, environment, name, arguments...)
	}
	node := func(path string, arguments ...string) oracles.Run {
		runner, absolutePathError := filepath.Abs(filepath.Join(oracles.Repository, "oracle/node.mjs"))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		return runCommand(
			nil,
			"node",
			append([]string{"--disable-warning=ExperimentalWarning", runner, path}, arguments...)...,
		)
	}
	if number < len(plan.Shards) {
		check := func(name string, result oracles.Run) {
			if expressionDisagreementError := expressionDisagreement(
				plan,
				number,
				answers[number],
				result,
			); expressionDisagreementError != nil {
				test.Fatalf("%s: %v", name, expressionDisagreementError)
			}
		}
		check("Node", node(port, "--cases", shard.Text, "80"))
		check(
			"native",
			runCommand([]string{"ASAN_OPTIONS=detect_leaks=0"}, products.sanitized, "--cases", shard.Text, "80"),
		)
		check("backend", node(products.backend, "--cases", shard.Text, "80"))
		if runtime.GOOS == "darwin" {
			report := runCommand(nil, "leaks", "--atExit", "--", products.release, "--cases", shard.Text, "80")
			if report.ExitCode != 0 {
				test.Fatalf("leaks: exit %d stdout %s stderr %s", report.ExitCode, report.Stdout, report.Stderr)
			}
		} else if runtime.GOOS == "linux" {
			check(
				"leaks",
				runCommand([]string{"ASAN_OPTIONS=detect_leaks=1"}, products.sanitized, "--cases", shard.Text, "80"),
			)
		} else {
			test.Fatalf("no leak check for %s", runtime.GOOS)
		}
		check("native release", runCommand(nil, products.release, "--cases", shard.Text, "80"))
		comparePrinterLibrary(test, "Prettier", oracles.Run{Stdout: npmAnswers}, shard.Specs)
		return
	}
	for _, side := range []struct {
		name   string
		result oracles.Run
	}{
		{"Node", node(port, "--cases", directory+"/gaps.txt", "80")},
		{"native", runCommand(
			[]string{"ASAN_OPTIONS=detect_leaks=1"},
			products.sanitized,
			"--cases",
			directory+"/gaps.txt",
			"80",
		)},
		{"backend", node(products.backend, "--cases", directory+"/gaps.txt", "80")},
	} {
		if side.result.ExitCode != 0 ||
			len(side.result.Stderr) != 0 ||
			string(side.result.Stdout) != string(units.GapWant) {
			test.Fatalf(
				"%s loud gaps: exit %d stderr %s diff %s",
				side.name,
				side.result.ExitCode,
				side.result.Stderr,
				firstDifference(string(side.result.Stdout), string(units.GapWant)),
			)
		}
	}
	result := runCommand(nil, "node", script, library, directory+"/gaps.json")
	if result.ExitCode != 0 || len(result.Stderr) != 0 {
		test.Fatalf("Go/Prettier gap proof: %s", result.Stderr)
	}
}
