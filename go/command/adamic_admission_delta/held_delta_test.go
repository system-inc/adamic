package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// heldDeltaMessage is the held stop's stderr in these tests: one line, exit 70, as a narrowing's tag test writes it,
// with no single quote, since the native stub echoes it inside one.
const heldDeltaMessage = `adamic: panic: narrowing failed: d is no longer kind "A"`

// heldDeltaCase is one run of a newly accepted program the backends stop on: what the native build prints before its
// stop, the JavaScript compile's marker, which go/tests/oracle/node/node.mjs reads to print the same, and the held-stop
// row's stderr, empty for no row.
type heldDeltaCase struct {
	nativeStdout, javascriptMarker, rowStderr string
	// nodeStops makes Node's own run of the source stop with exit 1 after its first line, so it never runs to the end.
	nodeStops bool
}

// heldDeltaCommand runs the delta over one program head newly accepts. Node runs the source to the end, printing
// before then number. Both backends print stdout's lines and stop with exit 70 and heldDeltaMessage. With a row, the
// held-stop list holds the program's path at the row's stderr.
func heldDeltaCommand(test *testing.T, testCase heldDeltaCase) (observation, report) {
	test.Helper()
	dir, _, base, head := commandFixture(test)
	message, encodeMessageError := json.Marshal(heldDeltaMessage)
	if encodeMessageError != nil {
		test.Fatal(encodeMessageError)
	}
	native := filepath.Join(test.TempDir(), "native")
	writeExecutable(
		test,
		native,
		"#!/bin/sh\nprintf '"+testCase.nativeStdout+"'\necho '"+heldDeltaMessage+"' >&2\nexit 70\n",
	)
	writeExecutable(
		test,
		head,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) echo '// "+testCase.javascriptMarker+"';;\n"+
			"build) cp '"+native+"' \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
	)
	nodeEnd := "console.log('number');"
	if testCase.nodeStops {
		nodeEnd = "process.exit(1);"
	}
	files := map[string]string{
		"corpus/input.a": "console.log('before');\nconsole.log('number');\n",
		// The JavaScript backend's output is the compile's marker: `STOP` prints before, then the stop; `OTHER`
		// prints other, then the stop. Node's run of the source has neither, and runs to the end.
		"go/tests/oracle/node/node.mjs": "import {readFileSync} from 'node:fs';const " +
			"s=readFileSync(process.argv[2],'utf8');if(s.includes('OTHER')){console.log('other');" +
			"console.error(" + string(message) + ");process.exit(70);}" +
			"console.log('before');if(s.includes('STOP')){console.error(" + string(message) + ");process.exit(70);}" +
			nodeEnd + "\n",
	}
	list := heldStopList{
		Comment: "Adding a row is a ruling, and a row names the test that holds its stop",
		Stops:   []heldStop{},
	}
	if testCase.rowStderr != "" {
		list.Stops = append(list.Stops, heldStop{
			Path:   "corpus/input.a",
			Stderr: testCase.rowStderr,
			Hatch: "language (Adamic.md#narrowing.read-after-writing-call, \"A narrowed read\"), line 2: " +
				"console.log('number');",
			Test: "go/command/adamic_admission_delta/held_delta_test.go: TestDeltaPassesAHeldStop",
		})
	}
	data, encodeListError := json.Marshal(list)
	if encodeListError != nil {
		test.Fatal(encodeListError)
	}
	files["go/tests/admission/held-stops.json"] = string(data)
	paths := []string{}
	for path, text := range files {
		if writeError := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o755); writeError != nil {
			test.Fatal(writeError)
		}
		paths = append(paths, path)
	}
	if _, addError := git(dir, append([]string{"add"}, paths...)...); addError != nil {
		test.Fatal(addError)
	}
	if _, commitError := git(dir, "commit", "-qm", "held stop input"); commitError != nil {
		test.Fatal(commitError)
	}
	sha, revisionError := git(dir, "rev-parse", "HEAD")
	if revisionError != nil {
		test.Fatal(revisionError)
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
		"corpus",
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr, observation.Stdout)
	}
	return observation, report
}

// A newly accepted program a held-stop row holds passes as a held stop, by the rule the agreement mode counts it a
// checked stop: both backends exit 70 with the row's exact stderr, print the start of what Node printed, and Node
// runs to the end. It's counted apart from agreeing and every other ruling, under held_stops with its path, and said
// as one, so a stop the daily passes never fails the gate (#ga8cxre).
func TestDeltaPassesAHeldStop(test *testing.T) {
	test.Parallel()
	observation, report := heldDeltaCommand(
		test,
		heldDeltaCase{nativeStdout: "before\\n", javascriptMarker: "STOP", rowStderr: heldDeltaMessage + "\n"},
	)
	if observation.Exit != 0 ||
		report.Verdict != "pass" ||
		report.HeldStops != 1 ||
		len(report.HeldStopPaths) != 1 ||
		report.HeldStopPaths[0] != "corpus/input.a" ||
		report.HeldStopCount != 1 {
		test.Fatal("held stop not passed", observation, report)
	}
	program := report.Programs[0]
	if program.Class != "newly-accepted" ||
		!program.HeldStop ||
		program.Agree == nil ||
		*program.Agree ||
		program.RuledRuntimeStop ||
		program.NegativeWitness ||
		report.NodeAgreements != 0 {
		test.Fatal("held stop not told apart from agreement or another ruling", observation, report)
	}
	if !strings.Contains("\n"+observation.Stderr, "\nheld stops passed: 1\n") ||
		!strings.Contains(observation.Stderr, "admitted corpus/input.a (adhoc): a held stop\n") {
		test.Fatal("held stop not said", observation)
	}
}

// Each run a held stop doesn't hold fails the gate as a disagreement: a row whose stderr is one byte off the
// backends', no row at all, a Node run that stops before its end, and backends that print a line Node never printed
// before their stop. Mutants (held-stops-delta.mutants.md): the stderr match dropped turns the first row green, and
// the prefix check dropped turns the last.
func TestDeltaFailsARunNoHeldStopHolds(test *testing.T) {
	test.Parallel()
	for name, testCase := range map[string]heldDeltaCase{
		"stderr one byte off": {
			nativeStdout:     "before\\n",
			javascriptMarker: "STOP",
			rowStderr:        heldDeltaMessage + ".\n",
		},
		"no row": {nativeStdout: "before\\n", javascriptMarker: "STOP"},
		"node stops early": {
			nativeStdout:     "before\\n",
			javascriptMarker: "STOP",
			rowStderr:        heldDeltaMessage + "\n",
			nodeStops:        true,
		},
		"stdout not a prefix": {
			nativeStdout:     "other\\n",
			javascriptMarker: "OTHER",
			rowStderr:        heldDeltaMessage + "\n",
		},
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			observation, report := heldDeltaCommand(test, testCase)
			if observation.Exit != 1 ||
				report.Verdict != "fail" ||
				report.HeldStops != 0 ||
				len(report.HeldStopPaths) != 0 ||
				report.Programs[0].HeldStop {
				test.Fatal("a run no held stop holds passed", observation, report)
			}
			if !strings.Contains("\n"+observation.Stderr, "\nheld stops passed: 0\n") ||
				!strings.Contains(observation.Stderr, "admitted corpus/input.a (adhoc): disagrees with Node\n") {
				test.Fatal("the disagreement not said", observation)
			}
		})
	}
}
