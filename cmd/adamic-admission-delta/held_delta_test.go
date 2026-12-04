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
// stop, the JavaScript compile's marker, which oracle/node.mjs reads to print the same, and the held-stop row's
// stderr, empty for no row.
type heldDeltaCase struct {
	nativeStdout, javascriptMarker, rowStderr string
	// nodeStops makes Node's own run of the source stop with exit 1 after its first line, so it never runs to the end.
	nodeStops bool
}

// heldDeltaCommand runs the delta over one program head newly accepts. Node runs the source to the end, printing
// before then number. Both backends print stdout's lines and stop with exit 70 and heldDeltaMessage. With a row, the
// held-stop list holds the program's path at the row's stderr.
func heldDeltaCommand(t *testing.T, c heldDeltaCase) (observation, report) {
	t.Helper()
	dir, _, base, head := commandFixture(t)
	message, err := json.Marshal(heldDeltaMessage)
	if err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(t.TempDir(), "native")
	writeExecutable(t, native, "#!/bin/sh\nprintf '"+c.nativeStdout+"'\necho '"+heldDeltaMessage+"' >&2\nexit 70\n")
	writeExecutable(t, head, "#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) echo '// "+c.javascriptMarker+"';;\nbuild) cp '"+native+"' \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n")
	nodeEnd := "console.log('number');"
	if c.nodeStops {
		nodeEnd = "process.exit(1);"
	}
	files := map[string]string{
		"corpus/input.a": "console.log('before');\nconsole.log('number');\n",
		// The JavaScript backend's output is the compile's marker: STOP prints before, then the stop; OTHER prints
		// other, then the stop. Node's run of the source has neither, and runs to the end.
		"oracle/node.mjs": "import {readFileSync} from 'node:fs';const s=readFileSync(process.argv[2],'utf8');if(s.includes('OTHER')){console.log('other');console.error(" + string(message) + ");process.exit(70);}console.log('before');if(s.includes('STOP')){console.error(" + string(message) + ");process.exit(70);}" + nodeEnd + "\n",
	}
	list := heldStopList{Comment: "Adding a row is a ruling, and a row names the test that holds its stop", Stops: []heldStop{}}
	if c.rowStderr != "" {
		list.Stops = append(list.Stops, heldStop{Path: "corpus/input.a", Stderr: c.rowStderr, Hatch: "language (docs/rulings.md:163, \"A narrowed read\"), line 2: console.log('number');", Test: "cmd/adamic-admission-delta/held_delta_test.go: TestDeltaPassesAHeldStop"})
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	files["cloud/admission-corpus/held-stops.json"] = string(data)
	paths := []string{}
	for path, text := range files {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0755); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if _, err := git(dir, append([]string{"add"}, paths...)...); err != nil {
		t.Fatal(err)
	}
	if _, err := git(dir, "commit", "-qm", "held stop input"); err != nil {
		t.Fatal(err)
	}
	sha, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	o := invokeCommand(t, dir, "--base", sha, "--head", sha, "--base-binary", base, "--head-binary", head, "--corpus", "corpus", "--json")
	var r report
	if err := json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		t.Fatal(err, o.Stderr, o.Stdout)
	}
	return o, r
}

// A newly accepted program a held-stop row holds passes as a held stop, by the rule the agreement mode counts it a
// checked stop: both backends exit 70 with the row's exact stderr, print the start of what Node printed, and Node
// runs to the end. It's counted apart from agreeing and every other ruling, under held_stops with its path, and said
// as one, so a stop the daily passes never fails the gate (#ga8cxre).
func TestDeltaPassesAHeldStop(t *testing.T) {
	t.Parallel()
	o, r := heldDeltaCommand(t, heldDeltaCase{nativeStdout: "before\\n", javascriptMarker: "STOP", rowStderr: heldDeltaMessage + "\n"})
	if o.Exit != 0 || r.Verdict != "pass" || r.HeldStops != 1 || len(r.HeldStopPaths) != 1 || r.HeldStopPaths[0] != "corpus/input.a" || r.HeldStopCount != 1 {
		t.Fatal("held stop not passed", o, r)
	}
	p := r.Programs[0]
	if p.Class != "newly-accepted" || !p.HeldStop || p.Agree == nil || *p.Agree || p.RuledRuntimeStop || p.NegativeWitness || r.NodeAgreements != 0 {
		t.Fatal("held stop not told apart from agreement or another ruling", o, r)
	}
	if !strings.Contains("\n"+o.Stderr, "\nheld stops passed: 1\n") || !strings.Contains(o.Stderr, "admitted corpus/input.a (adhoc): a held stop\n") {
		t.Fatal("held stop not said", o)
	}
}

// Each run a held stop doesn't hold fails the gate as a disagreement: a row whose stderr is one byte off the
// backends', no row at all, a Node run that stops before its end, and backends that print a line Node never printed
// before their stop. Mutants (held-stops-delta.mutants.md): the stderr match dropped turns the first row green, and
// the prefix check dropped turns the last.
func TestDeltaFailsARunNoHeldStopHolds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]heldDeltaCase{
		"stderr one byte off": {nativeStdout: "before\\n", javascriptMarker: "STOP", rowStderr: heldDeltaMessage + ".\n"},
		"no row":              {nativeStdout: "before\\n", javascriptMarker: "STOP"},
		"node stops early":    {nativeStdout: "before\\n", javascriptMarker: "STOP", rowStderr: heldDeltaMessage + "\n", nodeStops: true},
		"stdout not a prefix": {nativeStdout: "other\\n", javascriptMarker: "OTHER", rowStderr: heldDeltaMessage + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, r := heldDeltaCommand(t, c)
			if o.Exit != 1 || r.Verdict != "fail" || r.HeldStops != 0 || len(r.HeldStopPaths) != 0 || r.Programs[0].HeldStop {
				t.Fatal("a run no held stop holds passed", o, r)
			}
			if !strings.Contains("\n"+o.Stderr, "\nheld stops passed: 0\n") || !strings.Contains(o.Stderr, "admitted corpus/input.a (adhoc): disagrees with Node\n") {
				t.Fatal("the disagreement not said", o)
			}
		})
	}
}
