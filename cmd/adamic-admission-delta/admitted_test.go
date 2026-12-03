package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// admitted counts every corpus, so each admitted program is named on stderr with how it was judged, and listed in
// admitted_paths, even one outside the diff: J-1x881sm read admitted = 4 where its caller printed two (#1zscjp1).
// corpus/input.a is outside the diff here, since base and head are one commit, and only the head accepts it.
// Mutants: the stderr line per admitted program dropped, and each row's name is missing; admitted_paths left
// empty, and each row's list is wrong.
func TestAdmittedProgramsAreNamed(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name, corpus, native, budget string
		exit                         int
		verdict, judgment            string
	}{
		{"agrees", "witnesses", "42", "0", 0, "pass", "agrees with Node"},
		{"disagrees", "witnesses", "41", "0", 1, "fail", "disagrees with Node"},
		{"omitted", "fixtures", "42", "1", 0, "sampled", "not run on Node, omitted by the budget"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			dir, sha, base, head := commandFixture(test)
			writeExecutable(
				test,
				head,
				"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\nc) echo C;;\n"+
					"js) echo \"console.log('42');\";;\nbuild) printf '#!/bin/sh\\nprintf \""+
					testCase.native+
					"\\\\n\"\\n' > \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
			)
			blob, gitError := git(dir, "rev-parse", "HEAD:corpus/input.a")
			if gitError != nil {
				test.Fatal(gitError)
			}
			data, encodeError := json.Marshal(manifest{
				SHA:       sha,
				Generator: "generator.py",
				Corpora:   []corpus{{Name: testCase.corpus, Programs: []program{{Path: "corpus/input.a", Blob: blob}}}},
			})
			if encodeError != nil {
				test.Fatal(encodeError)
			}
			if writeError := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); writeError != nil {
				test.Fatal(writeError)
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
				"--manifest",
				filepath.Join(dir, "manifest.json"),
				"--json",
				"--timeout",
				"2s",
				"--budget",
				testCase.budget,
			)
			var report report
			if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
				test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
			}
			if observation.Exit != testCase.exit ||
				report.Verdict != testCase.verdict ||
				report.Admitted != 1 ||
				report.DiffCount != 0 {
				test.Fatalf(
					"exit %d, verdict %q, admitted %d, diff %d; want exit %d, %q, 1 admitted outside an empty diff: %s",
					observation.Exit,
					report.Verdict,
					report.Admitted,
					report.DiffCount,
					testCase.exit,
					testCase.verdict,
					observation.Stderr,
				)
			}
			if !reflect.DeepEqual(report.AdmittedPaths, []string{"corpus/input.a"}) {
				test.Fatalf("admitted_paths %q, want corpus/input.a", report.AdmittedPaths)
			}
			want := "\nadmitted corpus/input.a (" + testCase.corpus + "): " + testCase.judgment + "\n"
			if !strings.Contains("\n"+observation.Stderr, "\nadmitted: 1\n") ||
				!strings.Contains("\n"+observation.Stderr, want) {
				test.Fatalf(
					"stderr doesn't name the admitted program as %q: %s",
					strings.TrimSpace(want),
					observation.Stderr,
				)
			}
		})
	}
}
