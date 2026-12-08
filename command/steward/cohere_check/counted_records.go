package cohere_check

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/source/report"
)

// cohereRecord is the part of one of cohere's `--json` lines the step reads: its kind, and a finding's place, rule
// and words (cohere's schema/CohereOutput.schema.json). A summary is read again as a cohereSummary.
type cohereRecord struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Line    int64  `json:"line"`
	Column  int64  `json:"column"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

// countedRecords is what cohere's run said, read for the change: how many records, summaries and unreadable lines it
// wrote, how many findings over the whole tree, each finding in a file the change touches, and each summary, for the
// roots whose phases never ran (unjudgedRoots).
type countedRecords struct {
	records        int
	summaries      int
	unreadable     int
	findingsInTree int
	findings       []changeFinding
	summaryRecords []cohereSummary
}

// changeFinding is one of cohere's findings in a file the change touches: the report's Finding, and the finding as
// one line, `path:line rule` and cohere's words, for the Failure's lines.
type changeFinding struct {
	finding report.Finding
	place   string
	said    string
}

// countOfFindings is how many findings counted against the change, in words.
func (counted countedRecords) countOfFindings() string {
	if len(counted.findings) == 1 {
		return "1 finding"
	}
	return fmt.Sprintf("%d findings", len(counted.findings))
}

// fixAdvice follows cohere's own words in each finding, saying what to do.
const fixAdvice = "; fix it in this change, since cohere judges every file a change touches (`cohere` at the " +
	"root rewrites what it can)"

// readRecords reads cohere's `--json` output at outputPath, one record a line. A finding counts when its path, made
// relative by the first of roots it starts with, is one touched holds and cohere judges for the change. A line that
// isn't a JSON object is counted unreadable and read past, since the summary decides whether the run judged at all.
func readRecords(outputPath string, roots []string, touched map[string]bool) (countedRecords, error) {
	file, openError := os.Open(outputPath)
	if openError != nil {
		return countedRecords{}, openError
	}
	defer func() {
		// Ignored: the file was only read, so a close that fails loses nothing.
		_ = file.Close()
	}()
	var counted countedRecords
	// A summary line lists every ignore pattern with the paths it matched, so a line has no length bound: the reader
	// reads to each newline whole.
	reader := bufio.NewReader(file)
	for {
		line, readError := reader.ReadBytes('\n')
		if readError != nil && !errors.Is(readError, io.EOF) {
			return countedRecords{}, readError
		}
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			counted.count(trimmed, roots, touched)
		}
		if errors.Is(readError, io.EOF) {
			return counted, nil
		}
	}
}

// count reads one non-empty line of cohere's output into counted.
func (counted *countedRecords) count(line []byte, roots []string, touched map[string]bool) {
	var record cohereRecord
	if !bytes.HasPrefix(line, []byte("{")) || json.Unmarshal(line, &record) != nil {
		counted.unreadable++
		return
	}
	counted.records++
	switch record.Kind {
	case "summary":
		counted.summaries++
		var summary cohereSummary
		// A summary that parsed as a record but not as a summary's shape is counted, and holds no root to judge.
		if json.Unmarshal(line, &summary) == nil {
			counted.summaryRecords = append(counted.summaryRecords, summary)
		}
		return
	case "finding":
		counted.findingsInTree++
	default:
		return
	}
	path := relativePath(record.Path, roots)
	if !touched[path] || !judgedPath(path) {
		return
	}
	rule := record.Rule
	if rule == "" {
		rule = "Cohere"
	}
	said := strings.Join(strings.Fields(record.Message), " ")
	finding := report.Finding{File: new(path), Rule: rule, Message: said + fixAdvice}
	place := path
	if record.Line > 0 {
		finding.Line = new(uint64(record.Line))
		place = fmt.Sprintf("%s:%d", path, record.Line)
		if record.Column > 0 {
			finding.Column = new(uint64(record.Column))
		}
	}
	counted.findings = append(counted.findings, changeFinding{finding: finding, place: place + " " + rule, said: said})
}

// relativePath is a path cohere printed, relative to the root and slash-separated: absolute under one of roots, or
// already relative. A path outside every root stays as it is, and so matches no changed path.
func relativePath(path string, roots []string) string {
	slashed := filepath.ToSlash(path)
	for _, root := range roots {
		if strings.HasPrefix(slashed, root) {
			return strings.TrimPrefix(slashed, root)
		}
	}
	return slashed
}
