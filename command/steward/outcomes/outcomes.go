// Package outcomes reads what one of Adamic's tools said, its exit code and its own words, as one of steward's five
// outcomes. A code alone can't be read: exit 3 is a box's gap from the gate recipes, sandboxed-job.sh and the lay kit,
// the change's own refusal from run.py, a relation budget that isn't ok from the meter, and an input Loom couldn't
// fetch from prepare.sh. So every reading is a line the tool says its meaning with, and the code only picks which lines
// to look for.
//
// A step that runs a tool turns the reading into the steward library's own calls: Passed is nil, Failed an error,
// Refused steward.Refuse, NotNow steward.NotNow, TimedOut the step's deadline.
package outcomes

import (
	"fmt"
	"regexp"
	"strings"
)

// Outcome is how a tool's run ended, in steward's closed set (the steward contract's Verbs.md, exit codes).
type Outcome string

const (
	// Passed: the tool did its whole job and the tree is good by it.
	Passed Outcome = "Passed"
	// Failed: the tool ran and the tree is not good by it.
	Failed Outcome = "Failed"
	// Refused: the tool judged nothing, an input it couldn't read or a tool it needs that isn't there.
	Refused Outcome = "Refused"
	// NotNow: the box can't run it now, and the same run may pass on another box or later.
	NotNow Outcome = "NotNow"
	// TimedOut: the tool's own deadline passed.
	TimedOut Outcome = "TimedOut"
)

// Tool names whose exit and words are being read, since one code means different things from different tools.
type Tool string

const (
	// GateRecipe is a recipe built on cloud/gates/steps.sh.
	GateRecipe Tool = "GateRecipe"
	// SandboxedJob is a job that sources cloud/sandboxed-job.sh.
	SandboxedJob Tool = "SandboxedJob"
	// WaveCensus is a waveRecipes command of cloud/gates/diff-to-gates.json.
	WaveCensus Tool = "WaveCensus"
	// RunPy is the fast gate, cloud/fast-gate/run.py, in any of its modes.
	RunPy Tool = "RunPy"
	// Adamic is the compiler's own command, cmd/adamic.
	Adamic Tool = "Adamic"
	// Meter is the daily meter: cloud/meter-daily/run.sh and the stage3/meter/twice-daily.sh it runs, whose exit it
	// passes on.
	Meter Tool = "Meter"
	// MeterSubmit is the daily meter's cloud/meter-daily/submit.sh.
	MeterSubmit Tool = "MeterSubmit"
	// Prepare is the Loom runner's preparation of a test job, adamic-loom's runner/prepare.sh. Loom maps it at its own
	// side too; it is here so a step that reads a runner's log reads it the same way.
	Prepare Tool = "Prepare"
	// MarkdownBlocksPreflight is stage1/cohere/markdown_blocks/oracles' preflight, under its product budget.
	MarkdownBlocksPreflight Tool = "MarkdownBlocksPreflight"
)

// meaning is one thing a tool's exit code says: the code, the line that says it, and the outcome it reads as.
type meaning struct {
	exitCode int
	line     *regexp.Regexp
	outcome  Outcome
}

// boxGap is a box's own lack, never the tree's: the gate recipes' `GAP base: ` (cloud/gates/steps.sh:33-43),
// sandboxed-job.sh's `GAP sandboxed: ` (cloud/sandboxed-job.sh:295-300), the wave census's `GAP lay: `
// (cloud/gates/diff-to-gates.json:40-41) and the lay kit's own (Loom's contract/proof/lay.sh, its paragraph on exit
// 3), each one line and exit 3 before any verdict. Any tool can be run under the lay kit, so every tool reads it first.
var boxGap = meaning{
	exitCode: 3,
	line:     regexp.MustCompile(`^GAP [a-z]+: `),
	outcome:  NotNow,
}

// layFailure is the lay kit's `FAIL lay: `, exit 3: a pin no mirror holds, a broken gitlink, a product test that
// failed, the tree's and so the job's (lay.sh, the same paragraph).
var layFailure = meaning{exitCode: 3, line: regexp.MustCompile(`^FAIL lay: `), outcome: Failed}

// meterSaid is the head of a line cloud/meter-daily's scripts say: the time, then `meter-daily: ` (run.sh:44,
// submit.sh's say). A test's own say may print the words alone, so the head is optional.
const meterSaid = `^(\S+ meter-daily: )?`

// meanings holds what each tool's codes say, besides the lay kit's two, which every tool is read for first.
var meanings = map[Tool][]meaning{
	// The recipes' only own code is the box gap, read for every tool.
	GateRecipe:   nil,
	SandboxedJob: nil,
	WaveCensus:   nil,
	RunPy: {
		// RefusalExit with "refused: <why>": the change refused for its own reason by --list-units, its fast check or
		// darwin-vet (run.py:1626-1627, 1729-1730, 2329-2331, 2364-2365). The change is not good by it, so Failed.
		{exitCode: 3, line: regexp.MustCompile(`^refused: `), outcome: Failed},
		// FastCheckCantRunExit with "fast check couldn't run: <why>": the check's own failure, never the change's red
		// (run.py:1623-1624, 1726-1727, 2341-2344).
		{exitCode: 2, line: regexp.MustCompile(`^fast check couldn't run: `), outcome: Refused},
		// readsCensusCrashExit: --reads-census crashed, its traceback on stderr and nothing on stdout
		// (run.py:1514-1534).
		{exitCode: 2, line: regexp.MustCompile(`^Traceback \(most recent call last\):$`), outcome: Refused},
		// DarwinLegMissingExit: every failure was a darwin leg's record missing, evidence that isn't there yet and
		// never a failure (run.py:2333-2339, 4414-4419). The darwin phase says so (run.py:2982-2985), and a-check says
		// it of a path stopped for the darwin platform while it waits on that record (run.py:3057-3091).
		{
			exitCode: 4,
			line:     regexp.MustCompile(`^needs a darwin leg on a pool Mac \(Shackler\), recorded in `),
			outcome:  NotNow,
		},
		{exitCode: 4, line: regexp.MustCompile(`darwin platform missing: `), outcome: NotNow},
	},
	Adamic: {
		// platform.MissingExitCode, which only the typed platform stop exits with: a program that needs a platform this
		// box can't provide (cmd/adamic/main.go:346-349, 447-455; internal/platform/missing.go:12-14).
		{exitCode: 5, line: regexp.MustCompile(`^adamic: .*\bplatform missing: `), outcome: NotNow},
	},
	Meter: {
		// The record is whole and its relation budget is red (stage3/meter/twice-daily.sh:151-159): the run did its
		// job, and the red is what it measured, so Passed, the line kept as the finding the step reports beside it.
		{exitCode: 3, line: regexp.MustCompile(`^relation budget red: `), outcome: Passed},
		{exitCode: 3, line: regexp.MustCompile(meterSaid + `measured \S+ in \S+: OverBudget$`), outcome: Passed},
		// The record is whole and its relation budget is unknown, missing, or any status a 3 shouldn't carry. Adamic's
		// rule is that unknown isn't green (cloud/meter-daily/outcome.py:7-9, 36), so it can't be Passed. It is
		// Refused: the meter judged nothing of the budget, since the report it would judge from wasn't made or can't be
		// read (stage3/meter/report.py:265-293). Failed would say the budget was over, which nothing measured, and
		// NotNow would promise the same run may pass later, while checker diagnostics that block the entry block it
		// again.
		{exitCode: 3, line: regexp.MustCompile(`^relation budget \S+: `), outcome: Refused},
		{exitCode: 3, line: regexp.MustCompile(meterSaid + `measured \S+ in \S+: BudgetUnknown$`), outcome: Refused},
		// A Loom hand job held the box for the whole wait, so the day was skipped and nothing measured
		// (cloud/meter-daily/hand-jobs.sh:35-39, run.sh:92-104).
		{
			exitCode: 75,
			line: regexp.MustCompile(
				meterSaid + `a hand job still holds this box after \d+ s \(keeper \d+\): skipping today's run`,
			),
			outcome: NotNow,
		},
	},
	MeterSubmit: {
		// Not configured: submit.env doesn't name both secrets, so nothing was pushed or judged (submit.sh:84-96).
		{exitCode: 3, line: regexp.MustCompile(meterSaid + `not configured: `), outcome: Refused},
	},
	Prepare: {
		// The job is refused, nothing ran: its sha or base can't be fetched from the public repository, it doesn't
		// descend from its base, or a submodule isn't public on GitHub (prepare.sh:37-38, 87, 661-676). That is an
		// input the runner couldn't read, so Refused.
		{exitCode: 3, line: regexp.MustCompile(`^loom-runner prepare: refused: `), outcome: Refused},
		// A network step passed its own deadline twice: the preparation stalled, Loom's and never the change's
		// (prepare.sh:39-41, 185-189).
		{exitCode: 4, line: regexp.MustCompile(`^loom-runner prepare: prepareStalled: `), outcome: NotNow},
		// The instance couldn't be readied (disk, network, setup): Loom's, never the change's (prepare.sh:38-39). Every
		// one of its exit 2 paths says why on a line of its own first.
		{exitCode: 2, line: regexp.MustCompile(`^loom-runner prepare: `), outcome: NotNow},
	},
	MarkdownBlocksPreflight: {
		// The product budget's hard deadline passed and the preflight ended its children
		// (stage1/cohere/markdown_blocks/oracles/preflight_product_budget.go:24-43). Its line is the reason; a 124
		// without it is still TimedOut, read as a bare 124 in Read.
		{exitCode: 124, line: regexp.MustCompile(`^cooked: .+ exceeded \d+s hard deadline$`), outcome: TimedOut},
	},
}

// deadlineExit is the code of a deadline that passed: coreutils' `timeout` exits with it, and it is steward's own
// TimedOut (the steward contract's Verbs.md, exit codes). A command under `timeout` says nothing of its own when it is
// ended, so a 124 means a deadline passed even with no line to read.
const deadlineExit = 124

// Read is the outcome of a tool's run that exited exitCode and said output, its stdout and stderr together, with the
// reason: the line that said it. Exit 0 is Passed for every tool. Any other code is read by its line, first the lay
// kit's and then the tool's own, in that order. A 124 with no line read is TimedOut, its reason saying the 124 came
// bare. Any other code and output nothing here knows read as Failed, the tool's words kept whole as the reason, so
// nothing unread is ever taken for good. A Passed reading with a reason carries a finding the step reports beside its
// pass: the meter's red relation budget.
func Read(tool Tool, exitCode int, output string) (Outcome, string) {
	if exitCode == 0 {
		return Passed, ""
	}
	// A tool no mapping names has no meanings of its own, and is still read for the lay kit's lines and a bare 124.
	toolMeanings, isKnownTool := meanings[tool]
	lines := strings.Split(output, "\n")
	for _, candidate := range append([]meaning{boxGap, layFailure}, toolMeanings...) {
		if candidate.exitCode != exitCode {
			continue
		}
		for _, line := range lines {
			line = strings.TrimRight(line, "\r")
			if candidate.line.MatchString(line) {
				return candidate.outcome, strings.TrimSpace(line)
			}
		}
	}
	if exitCode == deadlineExit {
		return TimedOut, fmt.Sprintf("%s exited a bare 124, a deadline that passed with no line of its own: %s", tool,
			wordsOf(output))
	}
	if !isKnownTool {
		return Failed, fmt.Sprintf("%s, which no mapping reads, exited %d: %s", tool, exitCode, wordsOf(output))
	}
	return Failed, fmt.Sprintf("%s exited %d with words no meaning of it reads: %s", tool, exitCode, wordsOf(output))
}

// wordsOf is output trimmed, or says there was none, so a reason never ends on an empty colon.
func wordsOf(output string) string {
	words := strings.TrimSpace(output)
	if words == "" {
		return "no output"
	}
	return words
}
