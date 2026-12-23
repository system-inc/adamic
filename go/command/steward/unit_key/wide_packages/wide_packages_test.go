package wide_packages

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// runsOnEveryChange is why each package it names runs again on every change, by import path: a call in its tests, or
// in what they're built from, that can't be written so the build floor reads it.
var runsOnEveryChange = map[string]string{}

// No package's tests run again on every change, but for those runsOnEveryChange excuses. The tree is read as it
// stands, committed or not, so a call the floor can't read is said before it's committed.
// Mutant: a program put back behind a function's result, and native runs on every change.
func TestNoPackageRunsAgainOnEveryChange(test *testing.T) {
	test.Parallel()
	// The floor reads every package's Go and the scripts its tests start, and which files the tree tracks.
	// Reads: *.go
	// Reads: *.mjs
	// Reads: *.cjs
	// Reads: *.js
	// Reads: *.py
	// Reads: *.sh
	// A test can start node on a script of any name, and native starts it on Adamic's own source.
	// Reads: go/*.a
	// Reads: *go.mod
	// Reads: go.work
	// Reads: go/command/steward/policy/executors.txt
	// A line of executors.txt can bound a package's reads by the entries of a list, which the keyer then reads.
	// Reads: go/command/steward/policy/generated.json
	// Reads: go/command/steward/policy/compiler-dependencies.json
	// Reads: go/command/steward/policy/product-order.json
	// Reads paths: *
	packages, readError := Read(filepath.Join("..", "..", "..", "..", ".."), asItStands)
	if readError != nil {
		test.Fatal(readError)
	}
	if len(packages) == 0 {
		test.Fatal("the floor read no package, so this test holds nothing")
	}
	if findings := Findings(packages, runsOnEveryChange); len(findings) > 0 {
		test.Fatalf("%s", strings.Join(findings, "\n\n"))
	}
	test.Logf("%d packages read, none run again on every change but %d excused", len(packages), len(runsOnEveryChange))
}

// asItStands is closure.RunCommand with git's status answered as clean: a key is made for a commit alone, and this
// test keeps no key, only what the floor reads of the files as they are.
func asItStands(directory string, name string, arguments ...string) ([]byte, error) {
	if name == "git" && len(arguments) > 0 && arguments[0] == "status" {
		return nil, nil
	}
	return closure.RunCommand(directory, name, arguments...)
}

// A finding names the place and every package it runs again, once, and says how to write the call. An excused package
// is said nothing about, unless its excuse is empty or it needs none. A package that couldn't be read is said to be
// that, excused or not.
// Mutants: a package the floor can't read passed over; an excuse no longer needed kept; an excuse that covers a package
// that couldn't be read.
func TestAFindingNamesThePlaceAndEveryPackageItRunsAgain(test *testing.T) {
	test.Parallel()
	site := build_floor.Site{
		File:     "go/shared/start.go",
		Line:     12,
		Function: "start",
		Call:     "exec.Command",
		Why:      "unread: the program is a function result",
	}
	said := "go/shared/start.go:12 (exec.Command in start) unread: the program is a function result\n" +
		"The build floor can't read this, so a change to any file would run m/first, m/second again."
	packages := []Package{
		{ImportPath: "m/first", Unread: []build_floor.Site{site}},
		{ImportPath: "m/read"},
		{ImportPath: "m/failed", Failed: errors.New("disk full")},
		{ImportPath: "m/second", Unread: []build_floor.Site{site}},
	}
	failed := "m/failed couldn't be read, so nothing here says whether every change would run it again. This is a " +
		"fault of the machine or of a file, and no excuse answers it: disk full"
	for name, held := range map[string]struct {
		excused map[string]string
		want    []string
	}{
		"none excused": {nil, []string{failed, said, howToWriteIt}},
		"one excused": {
			map[string]string{"m/first": "its program is the reader's to name"},
			[]string{failed, strings.Replace(said, "m/first, ", "", 1), howToWriteIt},
		},
		"an empty excuse": {map[string]string{"m/first": " "}, []string{failed, said, howToWriteIt}},
		"every one excused, and one that needs none": {
			map[string]string{"m/first": "why", "m/second": "why", "m/failed": "why", "m/read": "why"},
			[]string{failed, "m/read is excused for running on every change, and it doesn't: take it off the list"},
		},
	} {
		if got := Findings(packages, held.excused); !slices.Equal(got, held.want) {
			test.Errorf("%s:\ngot  %q\nwant %q", name, got, held.want)
		}
	}
	if got := Findings([]Package{{ImportPath: "m/read"}}, nil); len(got) != 0 {
		test.Errorf("a tree the floor reads whole has the findings %q", got)
	}
}

// The floor says it couldn't read a package's sources by a site with no file. That is a failure, and never a start to
// write another way or excuse. Mutant: such a site kept among the starts.
func TestAFailedReadIsNoUnreadStart(test *testing.T) {
	test.Parallel()
	start := build_floor.Site{File: "a/a_test.go", Line: 3, Why: "unread: the program is a function result"}
	fault := build_floor.Site{Call: "the floor", Why: "couldn't read the unit's sources: a/b.go: input/output error"}
	read := packageOf("m/a", []build_floor.Site{fault, start}, nil)
	if read.Failed == nil || read.Failed.Error() != fault.Why || !slices.Equal(read.Unread, []build_floor.Site{start}) {
		test.Errorf("the package is %+v, want the fault %q as its failure and one start", read, fault.Why)
	}
}
