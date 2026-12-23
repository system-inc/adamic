package mutants

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// crowd stands in for bash: it answers each row by its Run cell, one of the words below, and keeps which ran and how
// many ran at once.
type crowd struct {
	mutex   sync.Mutex
	running int
	most    int
	ran     []string
	// full is closed once enough rows run at once, which each row waits for, a while.
	enough int
	filled sync.Once
	full   chan struct{}
}

// The words a row's Run cell holds for the crowd to answer it by.
const (
	// holds is red on its own test.
	holds = "holds"
	// needsRoom is red on its own test when it runs alone, and fails otherwise beside another.
	needsRoom = "needs room"
	// neverHolds fails without its own test's failure, alone too.
	neverHolds = "never holds"
	// settles builds products, and is red on its own test.
	settles = settlingCall + " ./double"
)

// newCrowd is a crowd whose rows wait for enough of them to run at once.
func newCrowd(enough int) *crowd {
	return &crowd{enough: enough, full: make(chan struct{})}
}

// tools is the crowd as a step's runner.
func (rows *crowd) tools() *steward.ToolRunner {
	return &steward.ToolRunner{
		Find: func(name string) (string, error) { return "/stand-in/" + name, nil },
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			asked := command.Arguments[len(command.Arguments)-1]
			rows.mutex.Lock()
			rows.running++
			rows.most = max(rows.most, rows.running)
			rows.ran = append(rows.ran, asked)
			if rows.running == rows.enough {
				rows.filled.Do(func() { close(rows.full) })
			}
			rows.mutex.Unlock()
			// Rows run one after another never fill the crowd, and go on without it.
			select {
			case <-rows.full:
			case <-time.After(2 * time.Second):
			}
			rows.mutex.Lock()
			beside := rows.running > 1
			rows.mutex.Unlock()
			word, _, _ := strings.Cut(asked, ":")
			says := "--- FAIL: TestStandinDouble (0.00s)\n"
			if word == neverHolds || word == needsRoom && beside {
				says = "--- FAIL: TestSomethingElse (9.99s)\n"
			}
			// Ignored: the words reach RunTool's own writers, which don't fail a write.
			_, _ = io.WriteString(command.StandardOutput, says)
			// The rows end together, so one that needs room is read while the others still run.
			time.Sleep(50 * time.Millisecond)
			rows.mutex.Lock()
			rows.running--
			rows.mutex.Unlock()
			return steward.ToolExit{Code: 1}, nil
		},
	}
}

// verifyCrowd runs Mutants over a change whose declaration holds a row for each of words, atOnce side by side, and says
// why it settles products.
func verifyCrowd(test *testing.T, rows *crowd, atOnce int, words ...string) gate_fixture.Verified {
	test.Helper()
	return verifyCrowdSaying(test, rows, atOnce, settlesBecause+"the test reads one.\n", words...)
}

// verifyCrowdSaying is verifyCrowd with why closing the declaration, so its rows keep their lines.
func verifyCrowdSaying(
	test *testing.T,
	rows *crowd,
	atOnce int,
	why string,
	words ...string,
) gate_fixture.Verified {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	var declared []string
	for index, word := range words {
		declared = append(declared, mutantRow(fmt.Sprintf("M%d", index+1), caughtPath, "TestStandinDouble",
			fmt.Sprintf("%s: %d", word, index+1)))
	}
	candidate := made.Commit(map[string]string{declarationPath: declaration(declared...) + "\n" + why})
	variables := gate_fixture.GoVariables()
	variables[steward.VariableBaseCommit] = base
	variables[steward.VariableChangeCommit] = candidate
	run := made.VerifyGiven([]steward.Step{mutantsStep(atOnce), passes}, variables,
		gate_fixture.Given{Tools: rows.tools()})
	leftAlone(test, made)
	return run
}

// Rows run side by side, as many as asked for and never more, each in a checkout of its own. Mutants: the rows run one
// after another, and no two are ever seen at once; the bound unread, and all six are.
func TestMutantsRunsRowsSideBySide(test *testing.T) {
	test.Parallel()
	rows := newCrowd(3)
	run := verifyCrowd(test, rows, 3, holds, holds, holds, holds, holds, holds)
	if run.ExitCode != 0 || len(rows.ran) != 6 {
		test.Fatalf("verify exited %d having run %q, want 0 and each of six rows once\n%s", run.ExitCode, rows.ran,
			run.Said())
	}
	if rows.most != 3 {
		test.Errorf("%d rows ran at once, want 3", rows.most)
	}
}

// A row that fails some other way beside the others runs again alone, and that run is the one that counts: one that
// holds alone is no red, and one that doesn't is red once. The reds are in the declaration's order though the rows end
// together. Mutants: the second run left out, and the row that only needed room is red; every outcome doubted, and the
// rows that held run again.
func TestMutantsRunsARowThatDoesntHoldAgainAlone(test *testing.T) {
	test.Parallel()
	rows := newCrowd(4)
	run := verifyCrowd(test, rows, 4, neverHolds, needsRoom, holds, neverHolds)
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	want := []string{
		declarationPath + ":5 MutantRedOnAnotherTest",
		declarationPath + ":8 MutantRedOnAnotherTest",
	}
	got := []string{}
	for _, finding := range run.Findings {
		got = append(got, fmt.Sprintf("%s:%d %s", *finding.File, *finding.Line, finding.Rule))
	}
	if !slices.Equal(got, want) {
		test.Errorf("the reds are %q, want %q\n%s", got, want, run.Said())
	}
	again := []string{neverHolds + ": 1", needsRoom + ": 2", neverHolds + ": 4"}
	if len(rows.ran) != 7 || !slices.Equal(rows.ran[4:], again) {
		test.Errorf("the rows ran as %q, want the four together and then %q alone", rows.ran, again)
	}
}

// A row that settles products runs with nothing beside it, after the others, since settling takes the whole machine.
// Mutant: the call unread, and the settling rows run beside the others.
func TestMutantsRunsARowThatSettlesProductsAlone(test *testing.T) {
	test.Parallel()
	rows := newCrowd(2)
	run := verifyCrowd(test, rows, 4, settles, holds, settles, holds)
	if run.ExitCode != 0 || rows.most != 2 {
		test.Errorf("verify exited %d with %d rows at once at most, want 0 and the 2 that settle nothing\n%s",
			run.ExitCode, rows.most, run.Said())
	}
	if last := []string{settles + ": 1", settles + ": 3"}; len(rows.ran) != 4 || !slices.Equal(rows.ran[2:], last) {
		test.Errorf("the rows ran as %q, want %q last, one after the other", rows.ran, last)
	}
}

// A machine has room for a row for each 8 of its cores, and for no more than its file system has names left for, but
// always for one. Mutant: the names unread, and a nearly full scratch is given 8 rows.
func TestMutantsRowsHaveRoomByCoresAndNames(test *testing.T) {
	test.Parallel()
	for _, machine := range []struct {
		cores      int
		free, held uint64
		want       int
	}{
		{cores: 64, free: 1_000_000, held: 1_000_000, want: 6},
		{cores: 64, free: 160_000_000, held: 160_000_000, want: 8},
		{cores: 64, free: 310_000, held: 1_000_000, want: 2},
		{cores: 64, free: 10, held: 1_000_000, want: 1},
		{cores: 64, want: 8},
		{cores: 16, free: 1_000_000, held: 1_000_000, want: 2},
		{cores: 4, free: 1_000_000, held: 1_000_000, want: 1},
	} {
		if got := rowsWithRoom(machine.cores, machine.free, machine.held); got != machine.want {
			test.Errorf("%d cores with %d of %d names free have room for %d rows, want %d", machine.cores, machine.free,
				machine.held, got, machine.want)
		}
	}
}

// Each row has a temporary directory of its own, named to it and to go/setup/sandboxed-job.sh, and what it leaves there
// goes when it ends, a read-only folder too, before the next row starts. Mutants: one directory for every row, and the
// second row's is refused; the folders left as they were, and the read-only one stays.
func TestMutantsRemovesWhatARowLeaves(test *testing.T) {
	test.Parallel()
	var given []string
	tools := steward.ToolRunner{
		Find: func(name string) (string, error) { return "/stand-in/" + name, nil },
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			for _, left := range given {
				if _, statError := os.Lstat(left); !errors.Is(statError, fs.ErrNotExist) {
					test.Errorf("the row before left %s (%v)", left, statError)
				}
			}
			named := map[string]string{}
			for _, entry := range command.Variables {
				name, value, _ := strings.Cut(entry, "=")
				named[name] = value
			}
			temporary := named["TMPDIR"]
			if temporary == "" || named[jobTemporaryVariable] != temporary || slices.Contains(given, temporary) {
				test.Errorf("the row was given TMPDIR %q and %s %q after %q, want one directory of its own",
					temporary, jobTemporaryVariable, named[jobTemporaryVariable], given)
			}
			given = append(given, temporary)
			source := filepath.Join(temporary, "copy", "source")
			if writeError := errors.Join(os.MkdirAll(source, 0o755), os.WriteFile(filepath.Join(source, "file"), nil,
				0o444), os.Chmod(source, 0o555)); writeError != nil {
				test.Error(writeError)
			}
			// Ignored: the words reach RunTool's own writers, which don't fail a write.
			_, _ = io.WriteString(command.StandardOutput, "--- FAIL: TestStandinDouble (0.00s)\n")
			return steward.ToolExit{Code: 1}, nil
		},
	}
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{declarationPath: declaration(
		mutantRow("A", caughtPath, "TestStandinDouble", runDouble),
		mutantRow("B", caughtPath, "TestStandinDouble", runDouble),
	)})
	run := verifyMutants(made, base, candidate, &tools)
	if run.ExitCode != 0 || len(given) != 2 || strings.Contains(run.StandardOutput, " stays: ") {
		test.Fatalf("verify exited %d having given %q, want 0 and two directories, both removed\n%s", run.ExitCode,
			given, run.Said())
	}
	if _, statError := os.Lstat(given[1]); !errors.Is(statError, fs.ErrNotExist) {
		test.Errorf("the last row left %s (%v)", given[1], statError)
	}
}

// A row that settles products in a declaration that doesn't say why is red at its line and never runs, so no product is
// built to find it out, while the row beside it does. A line that opens as one that says why and says nothing is none.
// Mutant: the reason unasked, and the row settles and passes.
func TestMutantsIsRedForARowThatSettlesWithoutSayingWhy(test *testing.T) {
	test.Parallel()
	for _, why := range []string{"", settlesBecause + "\n\n"} {
		rows := newCrowd(1)
		run := verifyCrowdSaying(test, rows, 1, why, settles, holds)
		if run.ExitCode != 1 || len(run.Findings) != 1 || run.Findings[0].Rule != "MutantSettlesWithoutWhy" {
			test.Fatalf("%q: verify exited %d with %q, want 1 with the settling row alone\n%s", why, run.ExitCode,
				gate_fixture.Places(run.Findings), run.Said())
		}
		if want := []string{holds + ": 2"}; !slices.Equal(rows.ran, want) {
			test.Errorf("%q: the rows ran as %q, want %q", why, rows.ran, want)
		}
	}
}
