package cohere_check

import (
	"fmt"
	"strings"

	"github.com/system-inc/steward-go/source/report"
)

// recordsFixtureRoots is where the records input fixtures keep their roots: TypeScript projects whose tsconfig names a
// main.ts that isn't there on purpose (#2r34c86), so cohere's run of each stops before its phases on every clean tree,
// and that stop is no gap of a change's.
const recordsFixtureRoots = "go/tests/typescript/fixtures/records/input-fixtures/"

// cohereSummary is the part of one of cohere's summary records the step reads for the root it judged
// (schema/CohereOutput.schema.json): its label, the root's path with the language after it in parentheses when the
// root was judged in more than one; its language; the error that stopped it, when one did; each phase's outcome; and
// the gaps that say a phase never ran, or that there was nothing to run it on.
type cohereSummary struct {
	Label    string `json:"label"`
	Language string `json:"language"`
	Error    string `json:"error"`
	Phases   []struct {
		Name    string `json:"name"`
		Outcome string `json:"outcome"`
		Detail  string `json:"detail"`
	} `json:"phases"`
	Gaps struct {
		PhasesNotRun      []string `json:"phasesNotRun"`
		NothingToCheck    bool     `json:"nothingToCheck"`
		EngineUnavailable *struct {
			Reason string `json:"reason"`
		} `json:"engineUnavailable"`
	} `json:"gaps"`
}

// root is the directory the summary judged, relative to the tree's root and slash-separated, "" for the root itself:
// its label without the language in parentheses, as ". (Go)" and "(Swift)" give it.
func (summary cohereSummary) root() string {
	label := strings.TrimSpace(summary.Label)
	if open := strings.LastIndex(label, "("); open >= 0 && strings.HasSuffix(label, ")") {
		label = strings.TrimSpace(label[:open])
	}
	if label == "." {
		return ""
	}
	return strings.Trim(label, "/")
}

// language is the language the summary judged its root in: its own word for it, or the one its label gives in
// parentheses, as a Swift summary's label alone says it.
func (summary cohereSummary) language() string {
	if summary.Language != "" {
		return summary.Language
	}
	label := strings.TrimSpace(summary.Label)
	if open := strings.LastIndex(label, "("); open >= 0 && strings.HasSuffix(label, ")") {
		return label[open+1 : len(label)-1]
	}
	return ""
}

// holds is whether the summary's root holds file, slash-separated from the tree's root.
func (summary cohereSummary) holds(file string) bool {
	root := summary.root()
	return root == "" || strings.HasPrefix(file, root+"/")
}

// blinded is cohere's own reason the summary's types or lint phase never ran, "" when both did: phases its gaps say
// it has no record of (phasesNotRun), with the error that stopped it, or a phase it never reached, with the phase's
// detail, such as "types bailed: 2 type diagnostics; lint findings against wrong semantics are noise". One type error
// blinds a project's lint, so a root left so judged none of its files.
func (summary cohereSummary) blinded() string {
	for _, name := range summary.Gaps.PhasesNotRun {
		if name != "types" && name != "lint" {
			continue
		}
		reason := "cohere has no record of its " + strings.Join(summary.Gaps.PhasesNotRun, ", ") + " phases"
		if summary.Error != "" {
			reason += ": " + summary.Error
		}
		return reason
	}
	for _, phase := range summary.Phases {
		if (phase.Name != "types" && phase.Name != "lint") || phase.Outcome != "not reached" {
			continue
		}
		reason := "its " + phase.Name + " phase was not reached"
		if phase.Detail != "" {
			reason += ": " + phase.Detail
		}
		return reason
	}
	return ""
}

// knownGap is whether the summary's stop is one a clean tree shows on the gate's boxes, and so no change's: a Swift
// engine a Linux box lacks (engineUnavailable), a root with nothing to check, and the records input fixtures' roots
// (recordsFixtureRoots). The Go files no target builds (the `!linux && !darwin` ones, cohere's unchecked gap) leave
// every phase of the Go root run, so blinded never names them.
func (summary cohereSummary) knownGap() bool {
	return summary.Gaps.EngineUnavailable != nil || summary.Gaps.NothingToCheck ||
		strings.HasPrefix(summary.root()+"/", recordsFixtureRoots)
}

// unjudgedRootRule is the rule of a finding for a root cohere never linted.
const unjudgedRootRule = "CohereRootUnjudged"

// unjudgedRoots are the reds for each root of summaries that holds a file of touched yet whose types or lint phase
// never ran (blinded), outside the known gaps (knownGap): one finding a root, naming it, cohere's reason and the
// touched files in it. A file counts in the deepest root of its language that holds it, since a nested project's
// files are its own, and a root's stop in a project above it never blinded them.
func unjudgedRoots(summaries []cohereSummary, touched []string) []changeFinding {
	held := map[int][]string{}
	for _, file := range touched {
		deepest := -1
		for index, summary := range summaries {
			if summary.language() != languageOf(file) || !summary.holds(file) {
				continue
			}
			if deepest < 0 || len(summary.root()) > len(summaries[deepest].root()) {
				deepest = index
			}
		}
		if deepest >= 0 {
			held[deepest] = append(held[deepest], file)
		}
	}
	unjudged := []changeFinding{}
	for index, summary := range summaries {
		reason := summary.blinded()
		if len(held[index]) == 0 || reason == "" || summary.knownGap() {
			continue
		}
		root := summary.root()
		if root == "" {
			root = "the tree's root"
		}
		said := fmt.Sprintf("cohere's %s run of %s judged none of its files, since %s; this change touches %s there",
			summary.language(), root, reason, strings.Join(held[index], ", "))
		unjudged = append(unjudged, changeFinding{
			finding: report.Finding{
				Rule: unjudgedRootRule,
				Message: said + "; fix what stopped it in this change, since one type error blinds a project's " +
					"lint and leaves every file in it unjudged",
			},
			place: root + " " + unjudgedRootRule,
			said:  said,
		})
	}
	return unjudged
}

// languageOf is the language cohere judges a file in, by its name: Go, TypeScript, or "" for neither.
func languageOf(file string) string {
	if strings.HasSuffix(file, ".go") {
		return "Go"
	}
	for _, suffix := range judgedSuffixes {
		if strings.HasSuffix(file, suffix) {
			return "TypeScript"
		}
	}
	return ""
}
