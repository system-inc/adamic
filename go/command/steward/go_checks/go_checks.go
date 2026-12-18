// Package go_checks is verify's steps that run the go command over the whole tree, as run.py's build and vet phases
// do on every gate: each runs whatever the change touched, since a change anywhere in the module can break a package
// that imports it.
//
//   - Build (build.go): every package compiles, `go build ./...`.
//   - Vet (vet.go): every package and its tests pass go vet, `go vet ./...`.
//
// Both run go through steward's RunTool from the root (runGo), with the gate's variables (gate.Variables) laid over the
// run's own, so the tree is built as every other go command of the gate builds it. Each declares, for a listing to key
// it on, the very packages it hands go (treeInputs), so its key is the closure it compiles. A failure that names places
// in the tree is the change's red, a Finding at each; one that names none failed before it judged the change (a module
// this machine's cache lacks, a go that can't read the module) and is refused, never red. Neither reads the change's
// paths: they judge the whole tree, the change's (gate.JudgedRoot), so they run without `STEWARD_BASE_COMMIT` as well,
// as a person runs them before sending.
package go_checks

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// treePackages are the packages Build and Vet hand go: every package of the tree, `./...` from the root, as go build
// and go vet name them.
var treePackages = []string{"./..."}

// treeInputs are what Build and Vet read, for a listing to key them on: the go list -deps closure of treePackages, the
// packages they hand go. run.py's goCommandInputs listed `./...` at the tree and named each package it found; the
// pattern names the same roots, and the listing's reader expands it with its own go list -deps at the checkout it
// keys, so a package the change adds or removes moves the key as it did. The closure holds each module's go.mod and
// go.sum and the workspace's go.work and go.work.sum, and every file a package embeds, so no path is declared beside
// it, and a change to no file of it (a document, a script) leaves the key. Whether the closure holds each package's
// tests is the reader's, by the step: Build compiles none, and Vet compiles them all.
func treeInputs() gate.Inputs {
	return gate.Inputs{Packages: slices.Clone(treePackages), Paths: []string{}}
}

// positioned is one line go build or go vet prints about a place in a Go file: its position, `<file>:<line>:<column>`,
// and what it says there. go vet says a package's type error with its own `vet: ` before the position, as it does for
// a test file that doesn't compile. Other lines, a `# package` header or the indented detail under a type error, are
// no place.
var positioned = regexp.MustCompile(`^(?:vet: )?(\S+\.go:\d+:\d+): (.+)$`)

// unfetched is what go says at an import's place when it couldn't have the module that provides it: words that start
// `<module>@<version>: `, such as `example.invalid/missing@v1.0.0: module lookup disabled by GOPROXY=off`; that name
// the module cache's download directory, as go says on a box whose module cache is read-only before it looks the
// module up (`mkdir <cache>/cache/download/example.invalid: read-only file system`, J-w3pn5w0); or that say the lookup
// was turned off with no module named, as go says at the import on a box whose cache it can write (J-dramezj). Each is
// the machine's module cache or its network, never a place the change wrote.
var unfetched = regexp.MustCompile(`^[^\s:@]+@v[^\s:]+: |/cache/download/|^module lookup disabled by GOPROXY=`)

// runGo is stepName's work: `go <arguments>` over treePackages from the root, with the gate's variables over the run's
// own, ended as the step ends. A go that exits 0 passes. A go that failed naming places in the tree's Go files is a
// red: a Finding at each, its rule the step's name, and a Failure with go's last lines. A go that failed naming no such
// place (placesIn) is refused, since it failed before it judged the change, as on a module this machine's cache lacks
// or a go.mod this go can't read; so is a go that couldn't be run, since it judged nothing.
func runGo(stepContext *steward.Context, stepName string, arguments ...string) error {
	// go compiles the change's code, so it runs as the thing under test in the change's tree (gate.InJudgedTree).
	return gate.InJudgedTree(stepContext, func(root string) error {
		return judgeGo(stepContext, root, stepName, arguments...)
	})
}

// judgeGo is runGo's work in the tree at root, which every tool the step runs meanwhile runs in.
func judgeGo(stepContext *steward.Context, root string, stepName string, arguments ...string) error {
	command := append(append([]string{}, arguments...), treePackages...)
	words := "go " + strings.Join(command, " ")
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "go",
		Arguments: command,
		Variables: gate.Variables(""),
		UnderTest: true,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.Refuse(fmt.Sprintf("%s couldn't run %s, so nothing was judged: %v", stepName, words, runError))
	}
	if !ran.Failed() {
		return nil
	}
	findings := placesIn(string(ran.Output), gate.Roots(root))
	if len(findings) == 0 {
		return steward.Refuse(fmt.Sprintf("%s exited %d naming no place in the tree, so it failed before it judged "+
			"the change, as on a module this machine's cache lacks: %s", words, ran.ExitCode, lastLines(ran.Lines())))
	}
	for _, finding := range findings {
		finding.Rule = stepName
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("%s failed at %d %s in the tree; fix each where it is named", words, len(findings),
			countedNoun(len(findings), "place", "places")),
		Lines: ran.Lines(),
		Rerun: new("go tool steward verify --step " + stepName),
	})
}

// placesIn are the Findings, their rule unset, of every line of go's output that names a place in a file of the tree
// at roots (positioned, read by gate.Place) and says something there other than a module go couldn't have
// (unfetched). A position that names no file of the tree, such as a dependency's in the module cache, is no place.
func placesIn(output string, roots []string) []report.Finding {
	findings := []report.Finding{}
	for line := range strings.SplitSeq(output, "\n") {
		parts := positioned.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if parts == nil || unfetched.MatchString(parts[2]) {
			continue
		}
		file, lineNumber, columnNumber, placed := gate.Place(parts[1], roots)
		if !placed {
			continue
		}
		findings = append(findings, report.Finding{
			File:    new(file),
			Line:    new(lineNumber),
			Column:  new(columnNumber),
			Message: parts[2],
		})
	}
	return findings
}

// lastLinesKept is how many of go's last lines a refusal says.
const lastLinesKept = 8

// lastLines is the last of a tool's lines in one line, "nothing said" when there are none.
func lastLines(lines []string) string {
	if len(lines) == 0 {
		return "nothing said"
	}
	return strings.Join(lines[max(0, len(lines)-lastLinesKept):], "; ")
}

// countedNoun is the noun that agrees with a count, singular for one.
func countedNoun(count int, one string, many string) string {
	if count == 1 {
		return one
	}
	return many
}
