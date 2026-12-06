package outcomes

import (
	"strings"
	"testing"
)

// Each recorded output below is what its tool prints, in the cited script's own words: the lines the mapping reads are
// copied from their format strings at zero's head (and adamic-loom's prepare.sh), with real values where a run printed
// them (the platform stop's line from a gate's go test log, the meter's red line from compiler_test.py), and the lines
// around them as the tool prints them before, so a reading has to find its line among others.

// gapBase is a recipe's run on a box that laid the tip alone: gate_begin's line, then gate_base's gap
// (cloud/gates/steps.sh:31, 39-41).
const gapBase = "gate format head 313e89744bc3421b6dec56f5524dae69436cd38f scratch " +
	"/run/loom-scratch/J-7f5jdwn/gate-format.Xr2Lq9\n" +
	"GAP base: the laid history holds no HEAD^, so the head's base can't be read on this box, which laid the tip alone; the recipe's ask needs --needs History\n"

// gapLay is the lay kit's guard on a box without the kit, the ask's own opening line (a job's command in Loom's ask).
const gapLay = "GAP lay: no kit\n"

// refusedListUnits is run.py --list-units refusing a change for its own reason, as adamic-loom's planner reads it
// (planner/census_test.go:830): "refused: <why>" on stderr, the why running onto a second line.
const refusedListUnits = "refused: coverage: no gate covers 1 changed path(s): docs/x.cjs\n" +
	"tools: docs/x.cjs:1 runs perf, which cloud/fast-gate/tools.txt doesn't declare\n"

// relationBudgetRed is twice-daily.sh's last step on a day over budget: report.md's own line, then the budget's line on
// stderr (stage3/meter/twice-daily.sh:150-158; stage3/meter/compiler_test.py:245).
const relationBudgetRed = "Relation budget: red; assignable 1,000,001 of 1,000,000 pairs; assignable cache 1,000,001 " +
	"pairs, past 1,000,000.\n" +
	"relation budget red: assignable 1000001 of 1000000 pairs; assignable cache 1,000,001 pairs, past 1,000,000\n"

// relationBudgetUnknown is the same step on a day the entry lowering was blocked (stage3/meter/report.py:269-270).
const relationBudgetUnknown = "Relation budget: unknown; assignable unread of 1,000,000 pairs; entry lowering " +
	"blocked by checker diagnostics, so no relation report.\n" +
	"relation budget unknown: assignable None of 1000000 pairs; entry lowering blocked by checker diagnostics, so no relation report\n"

// recordedRun is one tool's run as it printed it, and the reading the mapping must give it.
type recordedRun struct {
	name       string
	tool       Tool
	exitCode   int
	output     string
	wantResult Outcome
	wantReason string
}

// recordedRuns holds a run for every row of design-rest.md's table under 12, and each other code its tools name.
var recordedRuns = []recordedRun{
	{
		name:       "a gate recipe's box laid no HEAD^",
		tool:       GateRecipe,
		exitCode:   3,
		output:     gapBase,
		wantResult: NotNow,
		wantReason: "GAP base: the laid history holds no HEAD^, so the head's base can't be read on this box, which laid the tip alone; the recipe's ask needs --needs History",
	},
	{
		name:     "a sandboxed job on a tree a keeper laid",
		tool:     SandboxedJob,
		exitCode: 3,
		// cloud/sandboxed-job.sh:299-300, on stderr after the environment's own lines.
		output: "sandboxed-job: TMPDIR is /run/loom-scratch/J-7f5jdwn/tmp\n" +
			"GAP sandboxed: this tree carries no runner's manifest (.tracked), so the runner's lay didn't lay it (a keeper laid it: a git worktree with no submodules) and cohere's pin can't be proved here; the fix: ask the command with its sealed opening, 'source /opt/adamic-block/environment.sh && ...', so the placer sends it to a box whose runner lays the tree\n",
		wantResult: NotNow,
		wantReason: "GAP sandboxed: this tree carries no runner's manifest (.tracked), so the runner's lay didn't lay it (a keeper laid it: a git worktree with no submodules) and cohere's pin can't be proved here; the fix: ask the command with its sealed opening, 'source /opt/adamic-block/environment.sh && ...', so the placer sends it to a box whose runner lays the tree",
	},
	{
		name:     "a wave census on a sealed tree with no history",
		tool:     WaveCensus,
		exitCode: 3,
		// cloud/gates/diff-to-gates.json:40, the unit-census-entry recipe.
		output:     "GAP lay: the wave census reads its pinned base's history, which this box didn't lay, and a sealed tree's sandboxed_git commits it as one root with no base, so nothing of the wave ran; its ask needs --needs History\n",
		wantResult: NotNow,
		wantReason: "GAP lay: the wave census reads its pinned base's history, which this box didn't lay, and a sealed tree's sandboxed_git commits it as one root with no base, so nothing of the wave ran; its ask needs --needs History",
	},
	{
		name:       "the lay kit absent from a box, under run.py",
		tool:       RunPy,
		exitCode:   3,
		output:     gapLay,
		wantResult: NotNow,
		wantReason: "GAP lay: no kit",
	},
	{
		name:     "the lay kit's pin no mirror holds, the tree's",
		tool:     GateRecipe,
		exitCode: 3,
		// Loom's contract/proof/lay.sh, its paragraph on exit 3.
		output:     "FAIL lay: cohere at 0d6b3c1e2f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c: no mirror on this box holds it (looked in /srv/loom-mirrors/cohere.git)\n",
		wantResult: Failed,
		wantReason: "FAIL lay: cohere at 0d6b3c1e2f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c: no mirror on this box holds it (looked in /srv/loom-mirrors/cohere.git)",
	},
	{
		name:       "run.py refuses the change for its own reason",
		tool:       RunPy,
		exitCode:   3,
		output:     refusedListUnits,
		wantResult: Failed,
		wantReason: "refused: coverage: no gate covers 1 changed path(s): docs/x.cjs",
	},
	{
		name:     "run.py's darwin-vet reports a diagnostic",
		tool:     RunPy,
		exitCode: 3,
		// cloud/fast-gate/run.py:1724, 1729: the seconds on stdout whatever the exit, then the refusal.
		output: `{"seconds": 48.2}` + "\n" +
			"refused: darwin-vet: internal/apple/foundation: bridge.go:41:2: unreachable code\n",
		wantResult: Failed,
		wantReason: "refused: darwin-vet: internal/apple/foundation: bridge.go:41:2: unreachable code",
	},
	{
		name:     "run.py's fast check couldn't run",
		tool:     RunPy,
		exitCode: 2,
		// cloud/fast-gate/run.py:1618-1624, a listing asked without --tools.
		output:     "fast check couldn't run: --fast-check judges a change by the gate tools, so it needs --tools and never reads the tree's\n",
		wantResult: Refused,
		wantReason: "fast check couldn't run: --fast-check judges a change by the gate tools, so it needs --tools and never reads the tree's",
	},
	{
		name:     "run.py's reads census crashed",
		tool:     RunPy,
		exitCode: 2,
		// cloud/fast-gate/run.py:1531-1534: the traceback on stderr, nothing on stdout.
		output: "Traceback (most recent call last):\n" +
			"  File \"/opt/gate-tools/cloud/fast-gate/run.py\", line 1531, in readsCensusMain\n" +
			"    reds = readsGuardFindings(arguments.tree, arguments.tools)\n" +
			"subprocess.CalledProcessError: Command '['go', 'list', '-deps', '-test', './...']' returned non-zero exit status 1.\n",
		wantResult: Refused,
		wantReason: "Traceback (most recent call last):",
	},
	{
		name:     "run.py's gate whose only failure is a darwin leg's missing record",
		tool:     RunPy,
		exitCode: 4,
		// cloud/fast-gate/run.py:2982-2985, 4271-4280, 4537.
		output: "FIRST FAILURE (darwin, at 38.4 s):\n" +
			"needs a darwin leg on a pool Mac (Shackler), recorded in cloud/fast-gate/darwin-legs/<tip>.json at " +
			"darwinPaths 5f2a0c9e41d3b7a86e0f1c2d3b4a59687e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b, for " +
			"internal/apple/foundation/bridge.go: no darwin leg recorded for darwinPaths " +
			"5f2a0c9e41d3b7a86e0f1c2d3b4a59687e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b\n" +
			"(box load 3.1 on 16 cores at first failure)\n" +
			"red: 313e89744bc3421b6dec56f5524dae69436cd38f fast gate, first failure at darwin after 38.4 s (build 21.0 s, vet 9.2 s; branch none, session none), 0 fail, 912 pass\n",
		wantResult: NotNow,
		wantReason: "needs a darwin leg on a pool Mac (Shackler), recorded in cloud/fast-gate/darwin-legs/<tip>.json at darwinPaths 5f2a0c9e41d3b7a86e0f1c2d3b4a59687e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b, for internal/apple/foundation/bridge.go: no darwin leg recorded for darwinPaths 5f2a0c9e41d3b7a86e0f1c2d3b4a59687e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b",
	},
	{
		name:     "run.py's a-check of a path waiting on its darwin record",
		tool:     RunPy,
		exitCode: 4,
		// cloud/fast-gate/run.py:3082-3091.
		output: "FIRST FAILURE (a-check, at 112.7 s):\n" +
			"a-check failed for 1 file:\n" +
			"examples/apple/window.a: failed, expected checked (adamic: darwin platform missing: Apple's frameworks are generated from Xcode's SDK, which only a Mac has; set ADAMIC_APPLE_BINDINGS to a directory of generated bindings)\n",
		wantResult: NotNow,
		wantReason: "examples/apple/window.a: failed, expected checked (adamic: darwin platform missing: Apple's frameworks are generated from Xcode's SDK, which only a Mac has; set ADAMIC_APPLE_BINDINGS to a directory of generated bindings)",
	},
	{
		name:     "adamic needs a platform this box can't provide",
		tool:     Adamic,
		exitCode: 5,
		// cmd/adamic/main.go:346-349, the line as a gate's go test log recorded it on a Linux box.
		output:     "adamic: darwin platform missing: Apple's frameworks are generated from Xcode's SDK, which only a Mac has; set ADAMIC_APPLE_BINDINGS to a directory of generated bindings\n",
		wantResult: NotNow,
		wantReason: "adamic: darwin platform missing: Apple's frameworks are generated from Xcode's SDK, which only a Mac has; set ADAMIC_APPLE_BINDINGS to a directory of generated bindings",
	},
	{
		name:       "adamic's wrapped platform stop",
		tool:       Adamic,
		exitCode:   5,
		output:     "adamic: native: darwin platform missing: xcrun\n",
		wantResult: NotNow,
		wantReason: "adamic: native: darwin platform missing: xcrun",
	},
	{
		name:       "the meter's whole record over its relation budget",
		tool:       Meter,
		exitCode:   3,
		output:     relationBudgetRed,
		wantResult: Passed,
		wantReason: "relation budget red: assignable 1000001 of 1000000 pairs; assignable cache 1,000,001 pairs, past 1,000,000",
	},
	{
		name:       "the meter's whole record with its relation budget unknown",
		tool:       Meter,
		exitCode:   3,
		output:     relationBudgetUnknown,
		wantResult: Refused,
		wantReason: "relation budget unknown: assignable None of 1000000 pairs; entry lowering blocked by checker diagnostics, so no relation report",
	},
	{
		name:     "the meter's report.json holding no budget verdict",
		tool:     Meter,
		exitCode: 3,
		// stage3/meter/twice-daily.sh:155-157, the stand-in verdict when report.json has none.
		output:     "relation budget missing: assignable None of None pairs; no verdict in report.json\n",
		wantResult: Refused,
		wantReason: "relation budget missing: assignable None of None pairs; no verdict in report.json",
	},
	{
		name:     "run.sh's own line for a day over budget",
		tool:     Meter,
		exitCode: 3,
		// cloud/meter-daily/run.sh:44, 223.
		output:     "2026-11-24T06:17:02Z meter-daily: measured 62256b2847d0c1e5a9b3f6d8e2c4a7b9d1f3e5c7 in /var/lib/adamic-meter/runs/20261124T061702Z: OverBudget\n",
		wantResult: Passed,
		wantReason: "2026-11-24T06:17:02Z meter-daily: measured 62256b2847d0c1e5a9b3f6d8e2c4a7b9d1f3e5c7 in /var/lib/adamic-meter/runs/20261124T061702Z: OverBudget",
	},
	{
		name:       "run.sh's own line for a day with its budget unknown",
		tool:       Meter,
		exitCode:   3,
		output:     "2026-11-24T06:17:02Z meter-daily: measured 62256b2847d0c1e5a9b3f6d8e2c4a7b9d1f3e5c7 in /var/lib/adamic-meter/runs/20261124T061702Z: BudgetUnknown\n",
		wantResult: Refused,
		wantReason: "2026-11-24T06:17:02Z meter-daily: measured 62256b2847d0c1e5a9b3f6d8e2c4a7b9d1f3e5c7 in /var/lib/adamic-meter/runs/20261124T061702Z: BudgetUnknown",
	},
	{
		name:     "the meter's day skipped for a hand job",
		tool:     Meter,
		exitCode: 75,
		// cloud/meter-daily/hand-jobs.sh:34-38, said through run.sh's say; cloud/meter_daily_test.go:80.
		output: "2026-11-24T06:17:02Z meter-daily: a hand job holds this box (keeper 4242): waiting up to 1800 s, " +
			"reading every 60 s\n" +
			"2026-11-24T06:47:02Z meter-daily: a hand job still holds this box after 1800 s (keeper 4242): skipping today's run, never beside it\n",
		wantResult: NotNow,
		wantReason: "2026-11-24T06:47:02Z meter-daily: a hand job still holds this box after 1800 s (keeper 4242): skipping today's run, never beside it",
	},
	{
		name:     "the meter's submit not configured",
		tool:     MeterSubmit,
		exitCode: 3,
		// cloud/meter-daily/submit.sh:84-95.
		output:     "2026-11-24T09:02:11Z meter-daily: not configured: /etc/adamic-meter/submit.env is absent or unreadable; ADAMIC_METER_DEPLOY_KEY is unset; ADAMIC_METER_SUBMIT_TOKEN is unset. Nothing pushed, nothing submitted.\n",
		wantResult: Refused,
		wantReason: "2026-11-24T09:02:11Z meter-daily: not configured: /etc/adamic-meter/submit.env is absent or unreadable; ADAMIC_METER_DEPLOY_KEY is unset; ADAMIC_METER_SUBMIT_TOKEN is unset. Nothing pushed, nothing submitted.",
	},
	{
		name:     "prepare.sh refuses a sha it can't fetch",
		tool:     Prepare,
		exitCode: 3,
		// adamic-loom runner/prepare.sh:659-662: git's own last lines, then the refusal.
		output: "fatal: remote error: upload-pack: not our ref 0d6b3c1e2f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c\n" +
			"loom-runner prepare: refused: 0d6b3c1e2f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c can't be fetched from https://github.com/system-inc/adamic without credentials\n",
		wantResult: Refused,
		wantReason: "loom-runner prepare: refused: 0d6b3c1e2f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c can't be fetched from https://github.com/system-inc/adamic without credentials",
	},
	{
		name:     "prepare.sh couldn't ready the machine",
		tool:     Prepare,
		exitCode: 2,
		// adamic-loom runner/prepare.sh:603.
		output:     "loom-runner prepare: only 1180 MB free after trimming\n",
		wantResult: NotNow,
		wantReason: "loom-runner prepare: only 1180 MB free after trimming",
	},
	{
		name:     "prepare.sh stalled",
		tool:     Prepare,
		exitCode: 4,
		// adamic-loom runner/prepare.sh:188.
		output:     "loom-runner prepare: prepareStalled: git -C /var/lib/loom/units/tree fetch passed its 300 s deadline twice\n",
		wantResult: NotNow,
		wantReason: "loom-runner prepare: prepareStalled: git -C /var/lib/loom/units/tree fetch passed its 300 s deadline twice",
	},
	{
		name:     "the markdown blocks preflight past its hard deadline",
		tool:     MarkdownBlocksPreflight,
		exitCode: 124,
		// stage1/cohere/markdown_blocks/oracles/preflight_product_budget.go:41-42.
		output:     "cooked: preflight products exceeded 600s hard deadline\n",
		wantResult: TimedOut,
		wantReason: "cooked: preflight products exceeded 600s hard deadline",
	},
	{
		name:     "the meter ended by run.sh's timeout, a bare 124",
		tool:     Meter,
		exitCode: 124,
		// cloud/meter-daily/run.sh:61-81, 197: timeout ends twice-daily.sh after 3 hours, and run.sh's exit trap says
		// only that it failed.
		output:     "2026-11-24T09:17:02Z meter-daily: failed at meter (exit 124); nothing pushed; log /var/lib/adamic-meter/logs/20261124T061702Z.log\n",
		wantResult: TimedOut,
		wantReason: "Meter exited a bare 124, a deadline that passed with no line of its own: 2026-11-24T09:17:02Z meter-daily: failed at meter (exit 124); nothing pushed; log /var/lib/adamic-meter/logs/20261124T061702Z.log",
	},
	{
		name:     "the markdown blocks preflight ended by timeout with no output, a bare 124",
		tool:     MarkdownBlocksPreflight,
		exitCode: 124,
		// coreutils' timeout ends the command and says nothing.
		output:     "",
		wantResult: TimedOut,
		wantReason: "MarkdownBlocksPreflight exited a bare 124, a deadline that passed with no line of its own: no output",
	},
	{
		name:       "a tool no mapping names, a bare 124",
		tool:       Tool("Elsewhere"),
		exitCode:   124,
		output:     "",
		wantResult: TimedOut,
		wantReason: "Elsewhere exited a bare 124, a deadline that passed with no line of its own: no output",
	},
	{
		name:       "any tool's 0",
		tool:       Meter,
		exitCode:   0,
		output:     "2026-11-24T06:17:02Z meter-daily: measured 62256b2847d0c1e5a9b3f6d8e2c4a7b9d1f3e5c7 in /var/lib/adamic-meter/runs/20261124T061702Z: Succeeded\n",
		wantResult: Passed,
		wantReason: "",
	},
}

// Every recorded run reads as its outcome, with the line that said it as the reason.
func TestEveryRecordedRunReadsAsItsOutcome(test *testing.T) {
	test.Parallel()
	for _, run := range recordedRuns {
		test.Run(run.name, func(test *testing.T) {
			test.Parallel()
			outcome, reason := Read(run.tool, run.exitCode, run.output)
			if outcome != run.wantResult || reason != run.wantReason {
				test.Errorf(
					"%s exit %d read as %s, %q; want %s, %q",
					run.tool,
					run.exitCode,
					outcome,
					reason,
					run.wantResult,
					run.wantReason,
				)
			}
		})
	}
}

// One code, two meanings, told apart by the line alone: run.py's 3 with `refused: ` is the change's Failed, and the
// same tool's 3 with the lay kit's `GAP ` line is the box's NotNow. A mapping that reads the code and ignores the line
// gives both one outcome.
func TestOneCodeIsReadByItsLine(test *testing.T) {
	test.Parallel()
	refused, _ := Read(RunPy, 3, refusedListUnits)
	gap, _ := Read(RunPy, 3, gapLay)
	if refused != Failed || gap != NotNow {
		test.Errorf("run.py's 3 read as %s with refused: and %s with GAP lay:; want Failed and NotNow", refused, gap)
	}
	red, _ := Read(Meter, 3, relationBudgetRed)
	unknown, _ := Read(Meter, 3, relationBudgetUnknown)
	if red != Passed || unknown != Refused {
		test.Errorf("the meter's 3 read as %s red and %s unknown; want Passed and Refused", red, unknown)
	}
}

// A `GAP ` line with exit 3 is the box's, never the tree's, from whichever tool it came.
func TestAGapLineIsNeverTheTreesRed(test *testing.T) {
	test.Parallel()
	for _, tool := range []Tool{GateRecipe, SandboxedJob, WaveCensus, RunPy, Adamic, Meter, MeterSubmit, Prepare} {
		if outcome, reason := Read(tool, 3, gapBase); outcome != NotNow || !strings.HasPrefix(reason, "GAP base: ") {
			test.Errorf("%s's GAP base read as %s, %q; want NotNow with the GAP line", tool, outcome, reason)
		}
	}
}

// The meter's budget that is unknown, missing, or a status a 3 shouldn't carry is never Passed, since unknown isn't
// green (cloud/meter-daily/outcome.py:36).
func TestTheMetersUnknownBudgetIsNeverPassed(test *testing.T) {
	test.Parallel()
	for _, line := range []string{
		"relation budget unknown: assignable None of 1000000 pairs; relation report missing: run limited or did not complete",
		"relation budget missing: assignable None of None pairs; no verdict in report.json",
		"relation budget ok: assignable 299624 of 1000000 pairs; assignable cache 299,624 pairs, within 1,000,000",
	} {
		if outcome, _ := Read(Meter, 3, line+"\n"); outcome == Passed {
			test.Errorf("%q read as Passed", line)
		}
	}
}

// A code and words nothing reads are Failed with the words kept, and so is a known code without its line, and a tool
// no mapping names: nothing unread is taken for good, or for the box's.
func TestUnreadOutputIsFailedWithItsWordsKept(test *testing.T) {
	test.Parallel()
	for _, run := range []struct {
		name     string
		tool     Tool
		exitCode int
		output   string
	}{
		{
			"an unknown code", RunPy, 7,
			"panic: runtime error: index out of range [3] with length 3\ngoroutine 1 [running]:\n",
		},
		{"a known code without its line", RunPy, 4, "red: the gate stopped somewhere new\n"},
		{"the meter's 3 without a budget line", Meter, 3, "the meter said something else\n"},
		{"a tool no mapping names", Tool("Elsewhere"), 3, "refused: who knows\n"},
	} {
		outcome, reason := Read(run.tool, run.exitCode, run.output)
		if outcome != Failed || !strings.Contains(reason, strings.TrimSpace(run.output)) {
			test.Errorf("%s read as %s, %q; want Failed with %q kept", run.name, outcome, reason, run.output)
		}
	}
	if _, reason := Read(RunPy, 9, ""); !strings.HasSuffix(reason, ": no output") {
		test.Errorf("a run with no output read with the reason %q; want it to say there was none", reason)
	}
}

// Every tool the package names has its meanings, so none falls to the unknown tool's reading by a missing entry.
func TestEveryToolHasItsMeanings(test *testing.T) {
	test.Parallel()
	for _, tool := range []Tool{
		GateRecipe, SandboxedJob, WaveCensus, RunPy, Adamic, Meter, MeterSubmit, Prepare, MarkdownBlocksPreflight,
	} {
		if _, isKnownTool := meanings[tool]; !isKnownTool {
			test.Errorf("%s has no entry in meanings", tool)
		}
	}
}
