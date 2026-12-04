package tsprinter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/tsprinter/oracles"
)

// Not parallel: this is a small pin check on the external formatters, not a port benchmark.
func TestStatementUpstreamDifferences(test *testing.T) {
	directory := test.TempDir()
	root, absolutePathError := filepath.Abs(oracles.Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	recordsPath, absolutePathError := filepath.Abs("testdata/statement-upstream-differences.json")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// The same two harnesses over cohere's javascript package are tsprinter-go-oracle-v2, built ahead; the unit only
	// runs it, in the package's directory (#5qykzj5).
	command := bounded(
		test,
		oracles.PrinterGateGoOracle(test)+"/oracle",
		"-test.v",
		"-test.run=^TestAdamicStatementUpstreamDifferences$",
	)
	command.Dir = root + "/cohere/internal/format/javascript"
	command.Env = append(os.Environ(), "ADAMIC_TS_STATEMENT_UPSTREAM="+recordsPath)
	if output, combinedOutputError := combinedOutput(command); combinedOutputError != nil {
		test.Fatalf("Go: %v %s", combinedOutputError, output)
	} else {
		test.Log(string(output))
	}
	data, readError := os.ReadFile(recordsPath)
	if readError != nil {
		test.Fatal(readError)
	}
	var records []struct{ Source, Go, Prettier string }
	if decodeError := json.Unmarshal(data, &records); decodeError != nil {
		test.Fatal(decodeError)
	}
	cases := []map[string]string{}
	var want strings.Builder
	for _, record := range records {
		cases = append(cases, map[string]string{"Source": record.Source, "Want": record.Go})
		want.WriteString(
			"ok\t" + strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t").Replace(record.Go) + "\n",
		)
	}
	specs, encodeError := json.Marshal(cases)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	specsPath := filepath.Join(directory, "cases.json")
	if writeError := os.WriteFile(specsPath, specs, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	script, absolutePathError := filepath.Abs("testdata/embedded.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	bundles := root + "/cohere/internal/format/prettier/bundles"
	result := execute(test, nil, "node", script, bundles, specsPath)
	if result.ExitCode != 0 || len(result.Stderr) != 0 || string(result.Stdout) != want.String() {
		test.Fatalf(
			"embedded: exit %d stderr %s diff %s",
			result.ExitCode,
			result.Stderr,
			firstDifference(string(result.Stdout), want.String()),
		)
	}
	library := os.Getenv("ADAMIC_TS_PRETTIER")
	if library == "" {
		test.Skip(
			"set ADAMIC_TS_PRETTIER to an npm install of prettier@3.9.6; the gate skips this oracle until #xq2ecw6 (setup --gate-inputs) installs it",
		)
	}
	script, absolutePathError = filepath.Abs("testdata/statementDifferences.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result = execute(test, nil, "node", script, library, recordsPath)
	if result.ExitCode != 0 || len(result.Stderr) != 0 {
		test.Fatalf("npm: exit %d stderr %s", result.ExitCode, result.Stderr)
	}
	test.Log(string(result.Stdout))
}
