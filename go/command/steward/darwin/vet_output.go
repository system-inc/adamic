package darwin

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// vetPositioned is a line go vet prints for a package whose source doesn't type-check or parse: the vet tool's own
// check, "vet: " and the file's position (J-2vtq883 and J-5v7y2cj on go 1.27.1, a darwin-only test calling a moved
// function among them). It is printed so with -json too.
var vetPositioned = regexp.MustCompile(`^vet: (\S+\.go:\d+:\d+): (.*)$`)

// vetDiagnostic is one thing go vet said about a place: its position as go printed it, and its words.
type vetDiagnostic struct {
	position string
	message  string
}

// diagnosticLine is diagnostic as a failure's line: its place, as a file of the tree at roots when its position names
// one (gate.Place) and as go printed it otherwise, then its words.
func diagnosticLine(diagnostic vetDiagnostic, roots []string) string {
	if file, line, column, placed := gate.Place(diagnostic.position, roots); placed {
		return fmt.Sprintf("%s:%d:%d: %s", file, line, column, diagnostic.message)
	}
	return diagnostic.position + ": " + diagnostic.message
}

// analyzerFinding is one analyzer's finding as go vet -json prints it.
type analyzerFinding struct {
	Position string `json:"posn"`
	Message  string `json:"message"`
}

// analyzerFailure is an analyzer's own failure in a package as go vet -json prints it, which judges nothing.
type analyzerFailure struct {
	Error string `json:"error"`
}

// vetDiagnostics is what go vet -json reported in a package, read from its output as run.py's vetDiagnostics reads
// it: each vetPositioned line, and each analyzer's finding in a JSON object of package to analyzer to findings, its
// message followed by the analyzer's name; and apart from them each analyzer's own failure ({"error": ...}), which
// judges nothing. Nothing else go prints is either: a go: setup failure, a package that failed to load at an import's
// position, a build cache it can't open, a pattern naming no directory. Plain go vet prints an analyzer's finding in
// the shape a load failure takes, which is why the step vets with -json, which prints findings apart.
func vetDiagnostics(output string) (diagnostics []vetDiagnostic, analyzerFailures []string) {
	for position := 0; position < len(output); {
		end := strings.IndexByte(output[position:], '\n')
		if end < 0 {
			end = len(output)
		} else {
			end += position
		}
		line := output[position:end]
		if strings.HasPrefix(line, "{") {
			decoder := json.NewDecoder(strings.NewReader(output[position:]))
			var packages map[string]map[string]json.RawMessage
			if decoder.Decode(&packages) == nil {
				found, failed := analyzerDiagnostics(packages)
				diagnostics = append(diagnostics, found...)
				analyzerFailures = append(analyzerFailures, failed...)
				position += int(decoder.InputOffset())
				continue
			}
		}
		if fields := vetPositioned.FindStringSubmatch(line); fields != nil {
			diagnostics = append(diagnostics, vetDiagnostic{position: fields[1], message: fields[2]})
		}
		position = end + 1
	}
	return diagnostics, analyzerFailures
}

// analyzerDiagnostics is each finding of one JSON object of go vet -json, package to analyzer to findings, in the
// order of its packages' and analyzers' names, and each analyzer's own failure in words.
func analyzerDiagnostics(
	packages map[string]map[string]json.RawMessage,
) (diagnostics []vetDiagnostic, analyzerFailures []string) {
	for _, packageName := range slices.Sorted(maps.Keys(packages)) {
		for _, analyzer := range slices.Sorted(maps.Keys(packages[packageName])) {
			var findings []analyzerFinding
			if json.Unmarshal(packages[packageName][analyzer], &findings) == nil {
				for _, finding := range findings {
					diagnostics = append(diagnostics, vetDiagnostic{
						position: finding.Position,
						message:  finding.Message + " (" + analyzer + ")",
					})
				}
				continue
			}
			var failure analyzerFailure
			if json.Unmarshal(packages[packageName][analyzer], &failure) == nil && failure.Error != "" {
				analyzerFailures = append(analyzerFailures, packageName+" "+analyzer+": "+failure.Error)
			}
		}
	}
	return diagnostics, analyzerFailures
}
