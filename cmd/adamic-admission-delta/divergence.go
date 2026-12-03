package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// backendOutcome is one side of a ruled backend divergence: a run's exact stdout and stderr and its exit code.
type backendOutcome struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

// ruledBackendDivergence is one row of the list internal/oracle's backend divergence test pins
// (internal/oracle/testdata/backend_divergences.json, #tqm95v6): a fixture whose backends are ruled to differ,
// from each other, or, where Node is set, both from the source on Node while they agree with each other. The
// tool reads the oracle's own rows, never a list of its own. Format is set on a row whose fixture is built only as
// one bundled image (CommonJSBundle), whose outcomes are the installed-layout harness's, never a delta program's.
type ruledBackendDivergence struct {
	Fixture    string          `json:"fixture"`
	Name       string          `json:"name,omitempty"`
	Ruling     string          `json:"ruling"`
	Reason     string          `json:"reason"`
	Format     string          `json:"format,omitempty"`
	Node       *backendOutcome `json:"node,omitempty"`
	Native     backendOutcome  `json:"native"`
	JavaScript backendOutcome  `json:"javascript"`
}
type ruledBackendDivergenceList struct {
	Comment     string                   `json:"_comment"`
	Divergences []ruledBackendDivergence `json:"divergences"`
}

// rulingTask is the task a row's ruling names, #id, anywhere in its words.
var rulingTask = regexp.MustCompile(`#[0-9a-z]+`)

// repositoryPath says a path is a clean one inside the repository, as a list names a program.
func repositoryPath(path string) bool {
	return path != "" &&
		!filepath.IsAbs(path) &&
		filepath.ToSlash(filepath.Clean(path)) == path &&
		path != ".." &&
		!strings.HasPrefix(path, "../")
}

// readRuledBackendDivergences reads the oracle's rows. Each names its fixture once, a ruling naming its task,
// and its reason: the tool refuses the list otherwise, not only review.
func readRuledBackendDivergences(path string) (ruledBackendDivergenceList, error) {
	var list ruledBackendDivergenceList
	data, readError := os.ReadFile(path)
	if readError != nil {
		return list, readError
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&list); decodeError != nil {
		return list, decodeError
	}
	var extra json.RawMessage
	if decodeError := decoder.Decode(&extra); decodeError != io.EOF {
		return list, fmt.Errorf("ruled backend divergence list has trailing JSON")
	}
	if !strings.Contains(list.Comment, "Adding a row is a ruling") ||
		!strings.Contains(list.Comment, "@system_adamic") ||
		list.Divergences == nil {
		return list, fmt.Errorf("ruled backend divergence list needs its ruling header and divergences array")
	}
	fixtures := map[string]bool{}
	for index, row := range list.Divergences {
		if !repositoryPath(row.Fixture) {
			return list, fmt.Errorf("ruled backend divergence row %d needs its fixture's repository path", index+1)
		}
		if fixtures[row.Fixture] {
			return list, fmt.Errorf("ruled backend divergence fixture listed twice: %s", row.Fixture)
		}
		fixtures[row.Fixture] = true
		if strings.TrimSpace(row.Ruling) == "" || !rulingTask.MatchString(row.Ruling) {
			return list, fmt.Errorf("ruled backend divergence needs its ruling, naming its task: %s", row.Fixture)
		}
		if row.Reason == "" {
			return list, fmt.Errorf("ruled backend divergence needs its reason: %s", row.Fixture)
		}
	}
	return list, nil
}

// ran says a run is exactly this outcome: no execution error, and the same exit code, stdout and stderr, once the
// outcome's {root} is the checkout the run judged, root, as a held stop's row writes it: a native stop that names its
// program's file names it in the run's own scratch directory.
func (outcome backendOutcome) ran(observation observation, root string) bool {
	rooted := func(output string) string { return strings.ReplaceAll(output, "{root}", root) }
	return observation.Error == "" &&
		observation.Exit == outcome.ExitCode &&
		observation.Stdout == rooted(outcome.Stdout) &&
		observation.Stderr == rooted(outcome.Stderr)
}

// acceptsRuledBackendDivergence says a run that disagrees with Node is a ruled divergence. The program's path is a
// row's fixture, on a row that rules Node's side, and Node's run is exactly that row's Node outcome, and then one of
// two holds. Native and JavaScript agree with each other, as outputsAgree reads agreement (no execution error, the
// same exit code and stdout), and native's run is exactly the row's native outcome: the row's JavaScript outcome is
// carried but not compared, since JavaScript is held to native's exit and stdout, as outputsAgree holds it, so the
// javascript column is the oracle test's to check. Or the backends are apart, which a row rules where a test holds
// them apart on purpose (a weak reference native frees where Node's collector hasn't run, #d358hc1), and then each
// backend's run is exactly the row's, both columns compared, so neither moves unseen. A program on no row is never
// one, whatever it prints, and nor is a program at a row declaring a format: the delta lowers and runs every program
// as an ES module, and that row's runs are its bundled image's, in the installed layout, with each lib directory
// written <lib>. root is the checkout the runs judged, for a row's {root}.
func acceptsRuledBackendDivergence(
	path, root string,
	list ruledBackendDivergenceList,
	node, javascript, native observation,
) bool {
	for _, row := range list.Divergences {
		if row.Fixture != path || row.Node == nil || row.Format != "" {
			continue
		}
		if !row.Node.ran(node, root) || !row.Native.ran(native, root) {
			return false
		}
		if javascript.Error == "" &&
			native.Error == "" &&
			javascript.Exit == native.Exit &&
			javascript.Stdout == native.Stdout {
			return true
		}
		return row.JavaScript.ran(javascript, root)
	}
	return false
}
