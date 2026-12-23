package whole_suite

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// stateName is the file in the scratch, beside the tree, that Products' bash leaves its state in for Tests'.
const stateName = "settled-state.sh"

// unstartedExit is what a run ends with when Products settled and Tests never started: steward's exit for Refused,
// since such a run judged nothing.
const unstartedExit = 2

// Suite is Adamic's whole suite as one verify run runs it, in two steps: Products, then Tests over the very tree and
// shell state Products settled, handed on in the Suite itself. The library starts no step after one that failed, was
// refused or was held, so Tests runs only after Products passed; and a Tests with nothing handed to it refuses the
// run, so no run passes on products alone. A Suite is one run's: main makes one, hands its two steps to the library
// and ends the run through End.
type Suite struct {
	block  string
	lookup func(name string) (string, bool)
	keysOf func(open func() (*unit_key.Keyer, error)) (audit_reads.Keys, error)
	// planOf is planVerdicts, or a plan of a test's own, so a test of what the steps make of a plan keys no tree.
	planOf func(
		stepContext *steward.Context,
		commit string,
		history string,
		tree string,
		block string,
		temporary string,
		caches runnerCaches,
		lookup func(name string) (string, bool),
	) verdictPlan
	// settled is what Products settled, from its pass until Tests takes it, and nil before and after. The library runs
	// the two steps one after the other, so it holds no lock.
	settled *settledSuite
}

// NewSuite is the suite of one verify run, its image read from block (Block on a box Loom lays).
func NewSuite(block string) *Suite {
	return newSuite(block, os.LookupEnv, keysOfTree)
}

// newSuite is NewSuite with the variable naming the job's scratch read through lookup, and the keys its packages' reads
// are held to answered by keysOf, handed what opens the tree's keyer, so a test names its own scratch and keys the tree
// only when it is about the reads.
func newSuite(
	block string,
	lookup func(name string) (string, bool),
	keysOf func(open func() (*unit_key.Keyer, error)) (audit_reads.Keys, error),
) *Suite {
	return &Suite{block: block, lookup: lookup, keysOf: keysOf, planOf: planVerdicts}
}

// Products is the step before Tests. It skips and refuses the runs Tests does (judgedCommit); holds the run NotNow on a
// box with no image; and otherwise copies the commit into a scratch of its own, in the job's scratch where Loom's
// runner names one (scratchRootOf), plans what the verdicts cache asks of the run (planVerdicts), and settles the
// products of the packages the run doesn't reuse (productsScript). It hands all of it to Tests only when it passes, and
// removes the scratch itself when it doesn't, since Tests never starts then.
func (suite *Suite) Products(stepContext *steward.Context) error {
	commit, history, judgedError := judgedCommit(stepContext)
	if judgedError != nil {
		return judgedError
	}
	if _, statError := os.Stat(filepath.Join(suite.block, environmentScript)); statError != nil {
		return steward.NotNow(fmt.Sprintf("this box holds no image at %s (%v), and Adamic's suite runs in the "+
			"image's toolchain and caches; a box Loom lays for Adamic holds it", suite.block, unwrapped(statError)))
	}
	began := time.Now()
	root := scratchRoot(stepContext, ProductsName, suite.lookup)
	path, scratchError := os.MkdirTemp(root, scratchPrefix)
	if scratchError != nil {
		return steward.NotNow(fmt.Sprintf("this box can't make a scratch directory to copy %s into: %v", commit,
			scratchError))
	}
	settled := &settledSuite{
		commit:    commit,
		history:   history,
		scratch:   suiteScratch{root: root, path: path},
		tree:      filepath.Join(path, treeName),
		temporary: filepath.Join(path, temporaryName),
		state:     filepath.Join(path, stateName),
	}
	defer func() {
		if suite.settled != settled {
			settled.scratch.remove(stepContext.StandardOutput, ProductsName)
		}
	}()
	use, useError := watchScratch(path)
	if useError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch's room can't be read: %v\n", ProductsName, useError)
	}
	settled.scratch.use = use
	// Ignored: as above.
	fmt.Fprintf(stepContext.StandardOutput, "%s: copying %s and its submodules from the history\n", ProductsName,
		commit)
	if copyError := copyCommit(history, commit, settled.tree); copyError != nil {
		return copyError
	}
	if makeError := os.Mkdir(settled.temporary, 0o700); makeError != nil {
		return steward.NotNow(fmt.Sprintf("this box can't make the suite's temporary directory: %v", makeError))
	}
	logs, logsError := layTestLogs(path)
	if logsError != nil {
		return steward.NotNow(fmt.Sprintf("this box can't lay what the suite's test logs are written with: %v",
			logsError))
	}
	settled.logs = logs
	settled.caches = stepRunnerCaches(stepContext, ProductsName, suite.lookup)
	settled.plan = suite.planOf(stepContext, commit, history, settled.tree, suite.block, settled.temporary,
		settled.caches, suite.lookup)
	// Ignored: as above.
	fmt.Fprintf(stepContext.StandardOutput, "%s: the tree copied and its packages keyed in %d s\n", ProductsName,
		int(time.Since(began).Seconds()))
	if settleError := settle(stepContext, *settled, suite.block); settleError != nil {
		return settleError
	}
	suite.settled = settled
	return nil
}

// Tests is the step after Products. It skips and refuses the runs Products does (judgedCommit), and otherwise takes
// what Products settled, builds, vets and tests that tree in the state its products settled in (testsScript), and
// removes the scratch, whatever the suite said. With nothing settled, as in a run asked for Tests alone or one that
// went on past a Products that failed, it refuses, never skips: a skip would let a run pass with no test run. With the
// runner's verdicts cache laid, an Integrate or a Preview leaves out each package a pass recorded on main holds under
// its key, a Warm or a ReleaseCandidate runs every package and writes a pass for each that passed whole, and an
// Integrate that passed whole writes one for each package it ran (verdict_plan.go).
func (suite *Suite) Tests(stepContext *steward.Context) error {
	if _, _, judgedError := judgedCommit(stepContext); judgedError != nil {
		return judgedError
	}
	settled := suite.settled
	if settled == nil {
		return steward.Refuse(fmt.Sprintf("no test ran, since %s settled nothing for %s to run on: it didn't pass, "+
			"or the run didn't ask for it", ProductsName, TestsName))
	}
	suite.settled = nil
	defer settled.scratch.remove(stepContext.StandardOutput, TestsName)
	// Counted before the suite runs, so a run a signal cuts off still says what it reused.
	if countError := countReuse(stepContext, settled.plan); countError != nil {
		return countError
	}
	keys := func() (audit_reads.Keys, error) {
		return suite.keysOf(func() (*unit_key.Keyer, error) {
			if settled.plan.keyer != nil {
				return settled.plan.keyer, nil
			}
			return openKeyer(stepContext, settled.commit, settled.history, settled.tree, suite.block,
				settled.temporary, settled.caches)
		})
	}
	return runSuite(stepContext, settled.commit, settled.history, settled.tree, settled.temporary, settled.state,
		settled.arguments(suite.block), settled.plan, settled.logs, keys)
}

// End is what the run exits with, given exitCode, the library's, once every step has ended. A run that settled its
// products and never started Tests, as one asked for Products alone, exits unstartedExit where it would have passed,
// saying so on standardError, and its scratch, which Tests would have removed, is removed here.
func (suite *Suite) End(exitCode int, standardError io.Writer) int {
	settled := suite.settled
	if settled == nil {
		return exitCode
	}
	suite.settled = nil
	settled.scratch.remove(standardError, ProductsName)
	if exitCode != 0 {
		return exitCode
	}
	// Ignored: the exit already says the run didn't pass, and standard error is the only place left to say why.
	fmt.Fprintf(standardError, "steward: refused: %s settled for %s and %s never started, so no test ran\n",
		ProductsName, settled.commit, TestsName)
	return unstartedExit
}
