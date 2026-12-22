package whole_suite

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// ProductsName is the step's name, which Loom's clock on merges reads.
const ProductsName = "Products"

// ProductsDescription says what the step does.
const ProductsDescription = "Copies the commit the Tests step judges, sets its tree up in the box's image and " +
	"settles the products its tests read, saying how long the setup, the find pass and each wave took; a run Tests " +
	"skips skips it too"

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
	// settled is what Products settled, from its pass until Tests takes it, and nil before and after. The library runs
	// the two steps one after the other, so it holds no lock.
	settled *settledSuite
}

// settledSuite is what Products hands Tests: the commit judged and its history, the scratch with the commit's tree,
// the suite's temporary directory and the state its bash left, and the run's caches, verdict plan and test logs.
type settledSuite struct {
	commit    string
	history   string
	scratch   suiteScratch
	tree      string
	temporary string
	state     string
	caches    runnerCaches
	plan      verdictPlan
	logs      testLogs
}

// suiteScratch is the scratch the two steps share, directly in root, with the watch on its filesystem's room from
// Products' start, nil when the room can't be read.
type suiteScratch struct {
	root string
	path string
	use  *scratchUse
}

// remove says on output, as stepName, what the run took of the scratch's filesystem, then removes the scratch.
func (scratch suiteScratch) remove(output io.Writer, stepName string) {
	if scratch.use != nil {
		scratch.use.say(output, stepName)
	}
	removeScratch(output, stepName, scratch.root, scratchPrefix, scratch.path)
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
	return &Suite{block: block, lookup: lookup, keysOf: keysOf}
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
	settled.plan = planVerdicts(stepContext, commit, history, settled.tree, suite.block, settled.temporary,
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

// settle runs productsScript in one bash over settled's tree, handed the packages the plan reuses, and says what it
// took (sayProducts). It answers nil only when the script ended with 0, its products settled and its state left for
// Tests; each stage that fails ends the step as it says (stageOutcome).
func settle(stepContext *steward.Context, settled settledSuite, block string) error {
	arguments := append(settled.arguments(block), settled.plan.reusedDirectories(), settled.state)
	ran, runError := stepContext.RunTool(suiteTool(productsScript, arguments, settled.temporary, nil))
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.NotNow(fmt.Sprintf("bash couldn't settle the suite's products on this box: %v", runError))
	}
	sayProducts(stepContext, ran)
	if stageError := stageOutcome(stepContext, settled.commit, ran); stageError != nil {
		return stageError
	}
	if ran.ExitCode != 0 {
		return stepContext.Fail(report.Failure{
			Message: fmt.Sprintf("the products' script exited %d at %s, which none of its stages ends with, so no "+
				"test ran", ran.ExitCode, settled.commit),
			Lines: ran.Lines(),
		})
	}
	return nil
}

// arguments are the first eight the suite's scripts take, the same for each of them (suiteScript).
func (settled settledSuite) arguments(block string) []string {
	return slices.Concat([]string{settled.tree, block}, settled.caches.goCacheArguments(),
		settled.caches.productCacheArguments(), settled.logs.arguments())
}

// productsTook is a line productsScript or sandboxed_products says how long a stage took with: the setup, the find
// pass, or why there was none, and each wave.
var productsTook = regexp.MustCompile(`^(suite: set up in |suite: every package with tests reuses its pass|` +
	`sandboxed-job: products: (the find pass over |no find pass|wave [0-9]+ of [0-9]+ settled in ))`)

// sayProducts says on the step's output how long the setup, the find pass and each wave took, in the words the script
// said them (productsTook), read from all RunTool kept, since each package's own output comes between them; then the
// last lines it said that aren't among those, so a person reading a run that passed sees how its tree was set up.
func sayProducts(stepContext *steward.Context, ran steward.ToolResult) {
	took := []string{}
	for line := range strings.Lines(string(ran.Output)) {
		if line = strings.TrimRight(line, "\r\n"); productsTook.MatchString(line) {
			took = append(took, line)
		}
	}
	lines := slices.DeleteFunc(ran.Lines(), func(line string) bool { return slices.Contains(took, line) })
	for _, line := range slices.Concat(took, lines[max(0, len(lines)-suiteLinesSaid):]) {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: %s\n", ProductsName, line)
	}
}
