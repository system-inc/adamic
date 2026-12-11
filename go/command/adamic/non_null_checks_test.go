package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNonNullExplainChecks(test *testing.T) {
	test.Parallel()
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, probe := range []struct{ name, position, status, counts string }{
		{"narrowed", "2:42", "proven", "proven 1 checked 0"},
		{"present", "2:24", "checked", "proven 0 checked 1"},
		{"undefined", "3:24", "checked", "proven 0 checked 1"},
		{"null", "3:24", "checked", "proven 0 checked 1"},
		{"initializer", "3:26", "checked", "proven 0 checked 1"},
		{"let_initializer", "3:26", "checked", "proven 0 checked 1"},
		{"refuse_undefined", "1:13", "checked", "proven 0 checked 1"},
		{"refuse_null", "1:13", "checked", "proven 0 checked 1"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			// Reads: go/tests/oracle/testdata/non_null_*.ts
			path := "go/tests/oracle/testdata/non_null_checked_" + probe.name + ".ts"
			expression := "value!"
			if probe.name == "refuse_undefined" || probe.name == "refuse_null" {
				path = "go/tests/oracle/testdata/non_null_" + probe.name + ".ts"
				expression = probe.name[len("refuse_"):] + "!"
			}
			want := "adamic: predicate checks: proven 0 checked 0 unobservable 0\n" +
				path +
				":" +
				probe.position +
				": non-null assertion " +
				expression +
				": " +
				probe.status +
				"\nadamic: non-null checks: " +
				probe.counts +
				"\nadamic: checks: " +
				probe.counts +
				" unobservable 0\n"
			for _, backend := range []string{"c", "js", "build"} {
				test.Run(backend, func(test *testing.T) {
					test.Parallel()
					arguments := []string{backend, path, "--explain-checks"}
					if backend == "build" {
						arguments = append(arguments, "-o", filepath.Join(test.TempDir(), "program"), "--sanitize")
					}
					command := exec.Command(
						os.Args[0],
						append([]string{"-test.run=^TestExplainChecksDriver$", "--"}, arguments...)...,
					)
					command.Dir = repository
					command.Env = explainDriverEnvironment(test, os.Environ())
					var output bytes.Buffer
					var diagnostic bytes.Buffer
					command.Stdout = &output
					command.Stderr = &diagnostic
					if runError := command.Run(); runError != nil {
						test.Fatalf("%s: %v %s", backend, runError, diagnostic.Bytes())
					}
					if programStderr(test, diagnostic.String()) != want {
						test.Fatalf("%s explanation:\n%s\nwant:\n%s", backend, diagnostic.Bytes(), want)
					}
				})
			}
		})
	}
}
