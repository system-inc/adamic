package whole_suite

import "slices"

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

// arguments are the first eight the suite's scripts take, the same for each of them (suiteScript).
func (settled settledSuite) arguments(block string) []string {
	return slices.Concat([]string{settled.tree, block}, settled.caches.goCacheArguments(),
		settled.caches.productCacheArguments(), settled.logs.arguments())
}
