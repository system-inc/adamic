package oracle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/host_configuration"
)

func TestNodeProcessHostNewLine(test *testing.T) {
	test.Parallel()
	nodeProcessHostNewLine(test, filepath.Join(repository, "go/tests/typescript/fixtures/host/status.json"))
}

func nodeProcessHostNewLine(test *testing.T, statusPath string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/typescript/fixtures/host/23_newLine.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	var binary string
	var script string
	data, readError := os.ReadFile(statusPath)
	if readError != nil {
		test.Fatal(readError)
	}
	var rows []hostMeasurement
	if decodeError := json.Unmarshal(data, &rows); decodeError != nil {
		test.Fatal(decodeError)
	}
	found := false
	var truth run
	var configuration *host_configuration.Configuration
	var rowNumber int
	for index, row := range rows {
		if row.File == "23_newLine.a" {
			found = true
			configuration, rowNumber = row.Configuration, index+1
			truth = run{stdout: []byte(row.Node.Stdout), stderr: []byte(row.Node.Stderr), exitCode: row.Node.Exit}
			test.Run("node", func(test *testing.T) {
				test.Parallel()
				if why := host_configuration.Skip(index+1, row.Configuration); why != "" {
					test.Skipf(
						"node process host row %d: the node step needs node-without-inspector; set ADAMIC_HOST_NODE_WITHOUT_INSPECTOR",
						index+1,
					)
				}
				nodeBinary := host_configuration.Require(test, index+1, row.Configuration)
				actualNode := hostNodeWith(test, inputRun{}, nodeBinary, path)
				if difference := disagreement(truth, actualNode); difference != "" {
					test.Fatal("recorded Node: " + difference)
				}
			})
			_, binary, script = sanitized(test, "go/tests/typescript/fixtures/host/23_newLine.a")
		}
	}
	if !found {
		test.Fatal("missing recorded fixture")
	}
	test.Run("native", func(test *testing.T) {
		test.Parallel()
		if difference := disagreement(truth, execute(test, binary)); difference != "" {
			test.Fatal("native versus recorded Node: " + difference)
		}
	})
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := native.C(program)
	if strings.Count(code, "adamic_node_eol()") != 1 {
		test.Fatal("native EOL anchor changed")
	}
	mutant := filepath.Join(test.TempDir(), "newline-mutant")
	if buildError := native.Build(
		"#include \"adamic.h\"\nstatic adamic_string mutant_eol = ADAMIC_STRING(\"\\r\\n\");\n"+
			strings.Replace(code, "adamic_node_eol()", "&mutant_eol", 1),
		mutant,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	bad := execute(test, mutant)
	if bad.exitCode != 0 || len(bad.stderr) != 0 || disagreement(truth, bad) != "stdout differs" {
		test.Fatal("native mutant must fail only Node stdout comparison")
	}
	test.Run("javascript", func(test *testing.T) {
		test.Parallel()
		if why := host_configuration.Skip(rowNumber, configuration); why != "" {
			test.Skipf(
				"node process host row %d: the javascript step needs node-without-inspector; set ADAMIC_HOST_NODE_WITHOUT_INSPECTOR",
				rowNumber,
			)
		}
		nodeBinary := host_configuration.Require(test, rowNumber, configuration)
		if difference := disagreement(truth, hostNodeWith(test, inputRun{}, nodeBinary, script)); difference != "" {
			test.Fatal("JavaScript versus recorded Node: " + difference)
		}
		source, readError := os.ReadFile(script)
		if readError != nil {
			test.Fatal(readError)
		}
		anchor := `"\n"`
		if strings.Count(string(source), anchor) != 1 {
			test.Fatal("JavaScript EOL anchor changed")
		}
		jsMutant := filepath.Join(test.TempDir(), "newline-mutant.mjs")
		if writeError := os.WriteFile(
			jsMutant,
			[]byte(strings.Replace(string(source), anchor, `"\r\n"`, 1)),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		bad := hostNodeWith(test, inputRun{}, nodeBinary, jsMutant)
		if bad.exitCode != 0 || len(bad.stderr) != 0 || disagreement(truth, bad) != "stdout differs" {
			test.Fatal("JavaScript mutant must fail only Node stdout comparison")
		}
	})

	test.Log(
		"23_newLine native checks match recorded bytes; JavaScript and its CRLF mutant require the row's Node build",
	)
}
