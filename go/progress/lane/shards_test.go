package lane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/progress/adapted_tree"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// The upstream TypeScript suite is partitioned into manifest units (shards.json): file shards balanced from the
// measured census, exact groups for expensive suites, 16 symlink-watcher cases, and the publicApi byte comparison. Each
// is a TestShard_ test of its own (shards_generated_test.go), so Planner cuts them like any other tests and a red names
// its shard. Every one runs shard.py against the adapted tree product, built ahead (adapted_tree.Product), never a tree
// it builds.

// shardTeardown is what a shard's limit leaves of its test's deadline: shard.py's teardown after it kills upstream,
// writing its report and removing its view.
const shardTeardown = 5 * time.Second

type counts struct {
	Pass int `json:"pass"`
	Fail int `json:"fail"`
	Skip int `json:"skip"`
}

type unit struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	Expect  counts   `json:"expect"`
}

// repositoryRoot is the checkout's root, three directories above go/progress/lane.
func repositoryRoot(test testing.TB) string {
	test.Helper()
	// Reads: adamic/language/*
	// Reads: go/progress/*
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return root
}

// boundedPython runs python3 from root through the toolchain, ended when ctx is. It names python3 as a literal so the
// compiler census reads what it launches: the lane is a declared launcher, and a computed program would refuse it
// (go/command/steward/policy/run.py's launcherRefusal, #9vrgnd1).
func boundedPython(callerContext context.Context, root string, arguments ...string) *exec.Cmd {
	return toolchain.CommandContextIn(callerContext, root, "python3", arguments...)
}

// manifestUnit is the unit named name in the manifest at path.
func manifestUnit(path, name string) (unit, error) {
	data, readError := os.ReadFile(path)
	if readError != nil {
		return unit{}, readError
	}
	var manifest struct {
		Version int    `json:"version"`
		Units   []unit `json:"units"`
	}
	if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
		return unit{}, decodeError
	}
	if manifest.Version != 1 || len(manifest.Units) == 0 {
		return unit{}, fmt.Errorf("%s holds no version 1 units", path)
	}
	var found []unit
	for _, row := range manifest.Units {
		if row.Name == name {
			found = append(found, row)
		}
	}
	if len(found) != 1 || len(found[0].Command) == 0 {
		return unit{}, fmt.Errorf("%s holds %d commands for %s, not one", path, len(found), name)
	}
	return found[0], nil
}

// lineShardBudget is the most a shard runs, its teardown included, under a go test that has a deadline. The line runs
// a unit's test binary with a 3-hour -test.timeout (adamic-loom runner/prebuilt.go, testBinaryArguments), judges one
// that passes past its 60-second run budget timed out (protocol.RunBudgetSeconds), and kills a hang only at 15
// minutes, as void (protocol.HangCeilingSeconds). So the go test's deadline says nothing of the unit's budget there,
// and this keeps a slow or hung shard a red naming it inside the budget, as binding as the line has held it (Adamic
// Loom's condition on #pmrjrnr).
const lineShardBudget = 55 * time.Second

// shardLimit is when a shard's run ends and the STAGE3_SHARD_SECONDS it runs under, as seconds, its test's children's
// context being childContext (test_deadline.Context) at now. Under a go test with a deadline, as every line unit and
// every plain `go test` has, the run ends at that deadline or lineShardBudget from now, whichever is sooner, and the
// limit is that less a margin for teardown, so shard.py kills upstream and reports a timeout naming the shard before
// the run's end kills shard.py's process group, and that before go test's alarm ends the binary; a deadline that
// leaves no time is an error. Under a go test with none, as the Tests step's whole-suite run in one integrate job,
// which that job bounds, the end is the zero time, the context's own, and the limit is 0, none of the shard's own: no
// test holds a fixed time bound where no budget asks for one (Adamic Loom's ruling on #vrtg2dq).
func shardLimit(childContext context.Context, now time.Time) (time.Time, string, error) {
	deadline, bounded := childContext.Deadline()
	if !bounded {
		return time.Time{}, "0", nil
	}
	if budgetEnd := now.Add(lineShardBudget); budgetEnd.Before(deadline) {
		deadline = budgetEnd
	}
	limit := deadline.Sub(now) - shardTeardown
	if limit <= 0 {
		return time.Time{}, "", errors.New("the test's deadline leaves no time for the shard")
	}
	return deadline, strconv.FormatFloat(limit.Seconds(), 'f', 1, 64), nil
}

// runManifestShard runs the manifest's command for name against the adapted tree product and holds its report to
// the manifest: shard.py itself checks the unit's inputs hash, its exact test identities, baseline paths, failure
// titles and upstream exit, and this checks it passed with the counts the manifest expects.
func runManifestShard(test *testing.T, name string) {
	test.Helper()
	// adapted_tree.Product keys the tree through build_cache, which lists what the checkout tracks with git ls-files
	// and diff-files, and git reads the root .gitattributes to compare a file whose stat changed.
	// Reads: .gitattributes
	tree := filepath.Join(adapted_tree.Product(test), "tree")
	root := repositoryRoot(test)
	selected, manifestUnitError := manifestUnit(filepath.Join(root, "go/progress/lane/shards.json"), name)
	if manifestUnitError != nil {
		test.Fatal(manifestUnitError)
	}
	results := test.TempDir()
	runContext := test_deadline.Context(test)
	end, limit, limitError := shardLimit(runContext, time.Now())
	if limitError != nil {
		test.Fatalf("%s: %v", name, limitError)
	}
	if !end.IsZero() {
		var cancel context.CancelFunc
		runContext, cancel = context.WithDeadline(runContext, end)
		defer cancel()
	}
	// Every shard runs under python3, the one program the lane runs its shards with, so a manifest naming another is
	// refused here, never run unread. -E and -S keep python off the box's `PYTHON*` settings and site directories, as
	// the adapted tree's build runs it.
	if selected.Command[0] != "python3" {
		test.Fatalf(
			"%s: the manifest runs %q, and the lane runs its shards under python3 alone",
			name,
			selected.Command[0],
		)
	}
	command := boundedPython(runContext, root, append([]string{"-E", "-S", "-B"}, selected.Command[1:]...)...)
	command.Env = append(command.Env, "STAGE3_ADAPTED_TREE="+tree, "STAGE3_RESULTS="+results,
		"STAGE3_SHARD_SECONDS="+limit)
	stdout, stderr, captureError := child_guard.Capture(runContext, command)
	if captureError != nil {
		test.Fatalf("%s: %v\n%s%s", command, captureError, stdout, stderr)
	}
	data, readError := os.ReadFile(filepath.Join(results, name, "report.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	if verdictError := shardVerdict(name, data, selected.Expect); verdictError != nil {
		test.Fatal(verdictError)
	}
}

// failureText is one failed test as shard.py's report carries it: its title and the top of its error, cut there.
type failureText struct {
	Title string `json:"title"`
	Error string `json:"error"`
}

// shardVerdict reads the report.json shard.py wrote for name, data, and is nil when the shard passed with the counts
// the manifest expects, expect. Otherwise it's an error naming the shard, its status, counts and errors, then each
// failed test's title and error text, so a red that never recurs still says why it failed.
func shardVerdict(name string, data []byte, expect counts) error {
	var report struct {
		Status      string        `json:"status"`
		Counts      counts        `json:"counts"`
		Errors      []string      `json:"errors"`
		FailureText []failureText `json:"failure_text"`
	}
	if decodeError := json.Unmarshal(data, &report); decodeError != nil {
		return decodeError
	}
	if report.Status == "pass" && report.Counts == expect {
		return nil
	}
	var verdict strings.Builder
	fmt.Fprintf(
		&verdict,
		"%s: %s with %+v, where the manifest expects %+v: %v",
		name,
		report.Status,
		report.Counts,
		expect,
		report.Errors,
	)
	for _, failure := range report.FailureText {
		fmt.Fprintf(&verdict, "\n\n%s:\n    %s", failure.Title, strings.ReplaceAll(failure.Error, "\n", "\n    "))
	}
	return errors.New(verdict.String())
}
