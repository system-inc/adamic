package plan

import (
	"bytes"
	"errors"
	"go/format"
	"go/scanner"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// gofmtSkipped are the trees the gofmt check doesn't read, as the merge line's gofmt phase skips them
// (adamic-loom's protocol.GofmtPaths): cohere is its own module, held gofmt-clean by its own test;
// adamic/language/upstream is upstream's code; and go/performance/game is the Benchmarks Game's own Go entries, held
// byte for byte to their archive.
var gofmtSkipped = []string{"libraries/cohere/", "adamic/language/upstream/", "go/performance/game/"}

// regularFileModes are the modes git gives a file that isn't a link or a submodule.
var regularFileModes = []string{"100644", "100755"}

// checkGofmt finds each .go file the change adds or changes outside gofmtSkipped, at the path it has in the
// candidate, that gofmt would change, or can't format at all. The file is formatted by go/format, gofmt's own
// formatting, in the Go this steward is built with, which is the release go.mod names.
func checkGofmt(judged judged) (outcome, error) {
	var checked []gate.ChangedPath
	for _, changed := range judged.changes {
		if changed.CandidatePath == "" || !strings.HasSuffix(changed.CandidatePath, ".go") ||
			slices.ContainsFunc(gofmtSkipped, func(prefix string) bool {
				return strings.HasPrefix(changed.CandidatePath, prefix)
			}) {
			continue
		}
		checked = append(checked, changed)
	}
	var names []string
	for _, changed := range checked {
		if slices.Contains(regularFileModes, changed.CandidateMode) {
			names = append(names, changed.CandidateBlob)
		}
	}
	contents, readError := gate.ReadBlobs(judged.git, names)
	if readError != nil {
		return outcome{}, readError
	}
	found := outcome{
		message: "gofmt would change Go files the change adds or changes; run gofmt -w on each and commit it",
	}
	for _, changed := range checked {
		finding := report.Finding{File: new(changed.CandidatePath)}
		source, isFile := contents[changed.CandidateBlob]
		if !slices.Contains(regularFileModes, changed.CandidateMode) || !isFile {
			finding.Rule = "GofmtNotAFile"
			finding.Message = "isn't a regular file, so gofmt can't read it as Go source"
			found.reds = append(found.reds, finding)
			continue
		}
		formatted, formatError := format.Source(source)
		if formatError != nil {
			finding.Rule = "GofmtUnparsed"
			finding.Message = "gofmt can't format it: " + formatError.Error()
			var problems scanner.ErrorList
			if errors.As(formatError, &problems) && len(problems) > 0 && problems[0].Pos.Line > 0 {
				finding.Line = new(uint64(problems[0].Pos.Line))
				finding.Message = "gofmt can't format it: " + problems[0].Msg
			}
			found.reds = append(found.reds, finding)
			continue
		}
		if !bytes.Equal(formatted, source) {
			finding.Rule = "Gofmt"
			finding.Message = "isn't gofmt-formatted: run gofmt -w " + changed.CandidatePath
			found.reds = append(found.reds, finding)
		}
	}
	return found, nil
}
