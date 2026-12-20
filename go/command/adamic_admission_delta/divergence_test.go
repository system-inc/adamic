package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// landedBackendDivergences is the oracle's own list, the file the command reads by default, as landed.
func landedBackendDivergences(test *testing.T) []byte {
	test.Helper()
	// Reads: go/tests/oracle/testdata/backend_divergences.json
	data, readError := os.ReadFile(filepath.Join("..", "..", "tests", "oracle", "testdata", "backend_divergences.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	return data
}

// requireMissing is what installed-layout's caught fixture prints, the family #3sh9398's programs are in: the source
// on Node, an ES module, has no require, and both backends catch installed-layout's error and print it. Their stdout
// differs from Node's, so the run is no agreement (the uncaught fixture's differs only on stderr, which ordinary
// comparison doesn't read). These are the program's runs, not a ruling: the ruling comes only from the landed row.
var requireMissing = struct {
	path          string
	node, backend observation
}{
	"go/tests/oracle/testdata/node_commonjs_require_missing.a",
	observation{
		Stdout: "ReferenceError none require is not defined\nReferenceError none require is not defined\nafter\n",
	},
	observation{
		Stdout: "Error MODULE_NOT_FOUND Cannot find module 'source-map-support'\nError MODULE_NOT_FOUND Cannot find module 'source-map-support'\nafter\n",
	},
}

// rewriteLandedBackendDivergences is the landed list with change made to the row at fixture.
func rewriteLandedBackendDivergences(test *testing.T, fixture string, change func(*ruledBackendDivergence)) []byte {
	test.Helper()
	var list ruledBackendDivergenceList
	if decodeError := json.Unmarshal(landedBackendDivergences(test), &list); decodeError != nil {
		test.Fatal(decodeError)
	}
	changed := false
	for index := range list.Divergences {
		if list.Divergences[index].Fixture == fixture {
			change(&list.Divergences[index])
			changed = true
		}
	}
	if !changed {
		test.Fatalf("the landed list has no row at %s", fixture)
	}
	data, encodeError := json.Marshal(list)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return data
}

// backendDivergenceCommand runs the command on one newly admitted program at path, under the divergence list
// divergences, written where the command reads it by default. The source runs on Node as node, the JavaScript
// backend's output (marked `BACKEND`) as javascript, and the native build as native.
func backendDivergenceCommand(
	test *testing.T,
	path string,
	divergences []byte,
	node, javascript, native observation,
) (observation, report) {
	test.Helper()
	dir, _, base, head := commandFixture(test)
	outputs := test.TempDir()
	runs, encodeError := json.Marshal(map[string]observation{"node": node, "javascript": javascript})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	runsPath := filepath.Join(outputs, "runs.json")
	runsName, encodeError := json.Marshal(runsPath)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	for file, data := range map[string]string{
		"runs.json":     string(runs),
		"native.stdout": native.Stdout,
		"native.stderr": native.Stderr,
	} {
		if writeError := os.WriteFile(filepath.Join(outputs, file), []byte(data), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	nativeBinary := filepath.Join(outputs, "native")
	writeExecutable(test, nativeBinary, "#!/bin/sh\ncat '"+
		filepath.Join(outputs, "native.stdout")+
		"'\ncat '"+
		filepath.Join(outputs, "native.stderr")+
		"' >&2\nexit "+
		strconv.Itoa(native.Exit)+
		"\n")
	writeExecutable(
		test,
		head,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) echo '// BACKEND';;\nbuild) cp '"+
			nativeBinary+
			"' \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
	)
	for file, data := range map[string]string{
		path: "console.log('before');\n",
		"go/tests/oracle/node/node.mjs": "import {readFileSync} from 'node:fs';const runs=JSON.parse(readFileSync(" +
			string(runsName) +
			",'utf8'));const run=readFileSync(process.argv[2],'utf8').includes('BACKEND')?runs.javascript:runs.node;process.stdout.write(run.stdout);process.stderr.write(run.stderr);process.exitCode=run.exit;\n",
		"go/tests/oracle/testdata/backend_divergences.json": string(divergences),
	} {
		if createDirectoryError := os.MkdirAll(
			filepath.Dir(filepath.Join(dir, file)),
			0o755,
		); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if _, gitError := git(
		dir,
		"add",
		path,
		"go/tests/oracle/node/node.mjs",
		"go/tests/oracle/testdata/backend_divergences.json",
	); gitError != nil {
		test.Fatal(gitError)
	}
	if _, gitError := git(dir, "commit", "-qm", "ruled backend divergence input"); gitError != nil {
		test.Fatal(gitError)
	}
	sha, gitError := git(dir, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--corpus",
		filepath.Dir(path),
		"--json",
	)
	return observation, runtimeNotYetReport(test, observation)
}
func mustJson(test *testing.T, list ruledBackendDivergenceList) []byte {
	test.Helper()
	data, encodeError := json.Marshal(list)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return data
}

// A program at a landed row's fixture, whose Node and native runs are exactly the row's and whose backends agree, is
// that ruled divergence: counted apart from agreement, witnesses and run-time stops, under ruled_backend_divergences
// with its path, and said as ruled backend divergences: N, and the verdict passes. Mutant: drop
// node_commonjs_require_missing.a's row from go/tests/oracle/testdata/backend_divergences.json, and the verdict
// reads fail, so this goes red.
func TestBackendDivergenceCommandAccepted(test *testing.T) {
	test.Parallel()
	observation, report := backendDivergenceCommand(
		test,
		requireMissing.path,
		landedBackendDivergences(test),
		requireMissing.node,
		requireMissing.backend,
		requireMissing.backend,
	)
	if observation.Exit != 0 ||
		report.Verdict != "pass" ||
		report.RuledBackendDivergences != 1 ||
		len(report.RuledBackendDivergencePaths) != 1 ||
		report.RuledBackendDivergencePaths[0] != requireMissing.path ||
		report.BackendDivergenceCount == 0 {
		test.Fatal("ruled backend divergence not counted", observation, report)
	}
	program := report.Programs[0]
	if program.Class != "newly-accepted" ||
		!program.RuledBackendDivergence ||
		program.Agree == nil ||
		*program.Agree ||
		program.NegativeWitness ||
		program.RuledRuntimeStop ||
		report.NodeAgreements != 0 ||
		report.RuledRuntimeStops != 0 {
		test.Fatal(
			"ruled backend divergence not distinguished from agreement, a witness or a run-time stop",
			observation,
			report,
		)
	}
	if !strings.Contains(observation.Stdout, `"ruled_backend_divergences":1,`) ||
		!strings.Contains("\n"+observation.Stderr, "\nruled backend divergences: 1\n") {
		test.Fatal("count not said", observation)
	}
}

// Nothing else reads as a ruled divergence: the same runs at a path on no row, a row whose Node or native outcome
// differs from the run, and backends that disagree with each other each fail as any disagreement does. Mutants:
// acceptsRuledBackendDivergence matching the outcomes on any row's, without its path, accepts "a path on no row";
// without its Node comparison accepts "the row's Node outcome differs"; without its backends' agreement accepts
// "native and JavaScript disagree".
func TestBackendDivergenceCommandRefusals(test *testing.T) {
	test.Parallel()
	ruled := requireMissing
	for _, testCase := range []struct {
		name                     string
		path                     string
		divergences              []byte
		node, javascript, native observation
	}{
		{
			"a path on no row",
			"corpus/input.a",
			landedBackendDivergences(test),
			ruled.node,
			ruled.backend,
			ruled.backend,
		},
		{
			"the row's Node outcome differs",
			ruled.path,
			rewriteLandedBackendDivergences(test, ruled.path, func(row *ruledBackendDivergence) {
				row.Node.Stdout = "before\nafter\n"
			}),
			ruled.node,
			ruled.backend,
			ruled.backend,
		},
		{
			"the row's native outcome differs",
			ruled.path,
			rewriteLandedBackendDivergences(test, ruled.path, func(row *ruledBackendDivergence) {
				row.Native.Stdout = strings.ReplaceAll(row.Native.Stdout, "source-map-support", "typescript")
			}),
			ruled.node,
			ruled.backend,
			ruled.backend,
		},
		{
			"native and JavaScript disagree",
			ruled.path,
			landedBackendDivergences(test),
			ruled.node,
			observation{Stdout: strings.TrimSuffix(ruled.backend.Stdout, "after\n")},
			ruled.backend,
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			observation, report := backendDivergenceCommand(
				test,
				testCase.path,
				testCase.divergences,
				testCase.node,
				testCase.javascript,
				testCase.native,
			)
			if observation.Exit != 1 ||
				report.Verdict != "fail" ||
				report.RuledBackendDivergences != 0 ||
				len(report.RuledBackendDivergencePaths) != 0 ||
				report.Programs[0].RuledBackendDivergence {
				test.Fatal("not a ruled divergence, yet passed as one", observation, report)
			}
			if !strings.Contains("\n"+observation.Stderr, "\nruled backend divergences: 0\n") {
				test.Fatal("zero not said", observation)
			}
		})
	}
}

// A row rules Node's side only when its node is set, and every run is held whole: a row with no Node outcome, or a
// Node run that errs, is never a ruled divergence. Nor is a row declaring a format, even run exactly as it says, since
// its runs are a bundled image's in the installed layout. Mutant: acceptsRuledBackendDivergence without its format
// test accepts every CommonJSBundle row.
func TestBackendDivergenceExactRun(test *testing.T) {
	test.Parallel()
	var list ruledBackendDivergenceList
	if decodeError := json.Unmarshal(landedBackendDivergences(test), &list); decodeError != nil {
		test.Fatal(decodeError)
	}
	ruled := requireMissing
	if !acceptsRuledBackendDivergence(ruled.path, "", list, ruled.node, ruled.backend, ruled.backend) {
		test.Fatal("the ruled run refused")
	}
	timedOut := ruled.node
	timedOut.Error = "timeout"
	if acceptsRuledBackendDivergence(ruled.path, "", list, timedOut, ruled.backend, ruled.backend) {
		test.Error("a Node run that timed out accepted")
	}
	for _, row := range list.Divergences {
		if row.Node != nil {
			continue
		}
		backend := observation{Exit: row.Native.ExitCode, Stdout: row.Native.Stdout, Stderr: row.Native.Stderr}
		if acceptsRuledBackendDivergence(row.Fixture, "", list, observation{}, backend, backend) {
			test.Errorf("%s: a row that rules no Node outcome accepted", row.Fixture)
		}
	}
	bundled := 0
	for _, row := range list.Divergences {
		if row.Format == "" || row.Node == nil {
			continue
		}
		bundled++
		node := observation{Exit: row.Node.ExitCode, Stdout: row.Node.Stdout, Stderr: row.Node.Stderr}
		backend := observation{Exit: row.Native.ExitCode, Stdout: row.Native.Stdout, Stderr: row.Native.Stderr}
		if acceptsRuledBackendDivergence(row.Fixture, "", list, node, backend, backend) {
			test.Errorf("%s: a row declaring format %s accepted", row.Fixture, row.Format)
		}
	}
	if bundled == 0 {
		test.Error("no landed row declares a format, so nothing here tests one")
	}
}

// The list as landed reads: every row names its fixture once, a ruling naming its task, and its reason.
func TestBackendDivergenceListReads(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/testdata/backend_divergences.json
	list, readRuledBackendDivergencesError := readRuledBackendDivergences(
		filepath.Join("..", "..", "tests", "oracle", "testdata", "backend_divergences.json"),
	)
	if readRuledBackendDivergencesError != nil {
		test.Fatal(readRuledBackendDivergencesError)
	}
	if len(list.Divergences) == 0 {
		test.Fatal("the landed list holds no rows")
	}
}

// Each row names its fixture's repository path once, a ruling naming its task, and its reason: the tool refuses
// the list otherwise. Mutant: readRuledBackendDivergences without its ruling check reads "no ruling".
func TestBackendDivergenceRulingMetadata(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "divergences.json")
	write := func(list ruledBackendDivergenceList) {
		test.Helper()
		if writeError := os.WriteFile(path, mustJson(test, list), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	row := ruledBackendDivergence{
		Fixture:    requireMissing.path,
		Name:       "installed-layout",
		Ruling:     "@system_adamic, task #redxes2, Nov 3",
		Reason:     "The source on Node, an ES module, has no require.",
		Node:       &backendOutcome{Stdout: requireMissing.node.Stdout},
		Native:     backendOutcome{Stdout: requireMissing.backend.Stdout},
		JavaScript: backendOutcome{Stdout: requireMissing.backend.Stdout},
	}
	header := "Adding a row is a ruling routed to @system_adamic"
	write(ruledBackendDivergenceList{Comment: header, Divergences: []ruledBackendDivergence{row}})
	if _, readRuledBackendDivergencesError := readRuledBackendDivergences(
		path,
	); readRuledBackendDivergencesError != nil {
		test.Fatal("ruled row refused:", readRuledBackendDivergencesError)
	}
	for name, change := range map[string]func(*ruledBackendDivergenceList){
		"no ruling":          func(list *ruledBackendDivergenceList) { list.Divergences[0].Ruling = "" },
		"a ruling of spaces": func(list *ruledBackendDivergenceList) { list.Divergences[0].Ruling = "   " },
		"no ruling task": func(
			list *ruledBackendDivergenceList,
		) {
			list.Divergences[0].Ruling = "@system_adamic, Nov 3"
		},
		"no reason":        func(list *ruledBackendDivergenceList) { list.Divergences[0].Reason = "" },
		"no fixture":       func(list *ruledBackendDivergenceList) { list.Divergences[0].Fixture = "" },
		"fixture outside":  func(list *ruledBackendDivergenceList) { list.Divergences[0].Fixture = "../input.a" },
		"fixture absolute": func(list *ruledBackendDivergenceList) { list.Divergences[0].Fixture = "/input.a" },
		"fixture twice": func(
			list *ruledBackendDivergenceList,
		) {
			list.Divergences = append(list.Divergences, list.Divergences[0])
		},
		"header":         func(list *ruledBackendDivergenceList) { list.Comment = "" },
		"no divergences": func(list *ruledBackendDivergenceList) { list.Divergences = nil },
	} {
		changed := ruledBackendDivergenceList{Comment: header, Divergences: []ruledBackendDivergence{row}}
		change(&changed)
		write(changed)
		if _, readRuledBackendDivergencesError := readRuledBackendDivergences(
			path,
		); readRuledBackendDivergencesError == nil {
			test.Errorf("%s accepted", name)
		}
	}
}

// A row may rule the backends apart, where a test holds them apart on purpose (#d358hc1): then each of the three runs
// must be exactly the row's, so the run where native prints what its row says, JavaScript what its row says and Node
// what its row says is ruled, and any one of them a byte off is not. A row's {root} is the checkout the runs judged, so
// a stop naming its program's file there is ruled at that checkout and at no other. Mutants (agreement.mutants.md):
// the JavaScript column unread for backends apart, so a JavaScript run a byte off is ruled; {root} unexpanded, so the
// rooted stop isn't.
func TestRuledBackendsApart(test *testing.T) {
	test.Parallel()
	const root = "/tmp/admission-agreement-1/head"
	row := ruledBackendDivergence{
		Fixture: "corpus/weak.a",
		Ruling:  "@system_adamic, task #k1avvp1",
		Reason:  "native frees what Node's collector hasn't yet",
		Node:    &backendOutcome{Stdout: "while held: b\nafter: b false\n"},
		Native: backendOutcome{
			Stdout:   "while held: b\n",
			Stderr:   "adamic: panic: at {root}/corpus/weak.a:4:1\n",
			ExitCode: 70,
		},
		JavaScript: backendOutcome{Stdout: "while held: b\nafter: b false\n"},
	}
	list := ruledBackendDivergenceList{
		Comment:     "Adding a row is a ruling routed to @system_adamic",
		Divergences: []ruledBackendDivergence{row},
	}
	node := observation{Stdout: "while held: b\nafter: b false\n"}
	javascript := observation{Stdout: "while held: b\nafter: b false\n"}
	native := observation{
		Stdout: "while held: b\n",
		Stderr: "adamic: panic: at " + root + "/corpus/weak.a:4:1\n",
		Exit:   70,
	}
	if !acceptsRuledBackendDivergence("corpus/weak.a", root, list, node, javascript, native) {
		test.Fatal("the runs the row pins, backends apart, aren't ruled")
	}
	off := func(observation observation) observation {
		observation.Stdout += "x"
		return observation
	}
	for name, runs := range map[string][3]observation{
		"JavaScript a byte off": {node, off(javascript), native},
		"native a byte off":     {node, javascript, off(native)},
		"Node a byte off":       {off(node), javascript, native},
	} {
		if acceptsRuledBackendDivergence("corpus/weak.a", root, list, runs[0], runs[1], runs[2]) {
			test.Errorf("%s: ruled, want it disagreeing", name)
		}
	}
	if acceptsRuledBackendDivergence(
		"corpus/weak.a",
		"/tmp/admission-agreement-2/head",
		list,
		node,
		javascript,
		native,
	) {
		test.Error("a stop naming another checkout is ruled, want it disagreeing")
	}
	if acceptsRuledBackendDivergence("corpus/other.a", root, list, node, javascript, native) {
		test.Error("a path on no row is ruled")
	}
}
