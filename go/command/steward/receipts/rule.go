package receipts

// A Rule is why a run gets no receipt.
type Rule string

const (
	// RuleWroteTracked is a tracked file the run asked about that something in the job wrote: the run may have read
	// other bytes than the table answers with. What the job's setup and other packages wrote counts alike.
	RuleWroteTracked Rule = "WroteTracked"
	// RuleSawOtherwise is a path that showed the run something other than the table's answer at the run's own tree.
	RuleSawOtherwise Rule = "SawOtherwise"
	// RuleUntracked is a path of the tree that git doesn't hold and the run found, without having made it.
	RuleUntracked Rule = "Untracked"
	// RuleNodeModules is one in an npm install, which no job checks against its tracked sum.
	RuleNodeModules Rule = "NodeModules"
	// RuleListedUntracked is a folder the run listed that held a name git doesn't, and that the run didn't make.
	RuleListedUntracked Rule = "ListedUntracked"
	// RuleGit is a read of a repository's own files. The recording holds no arguments, so what was asked can't be told.
	RuleGit Rule = "Git"
	// RuleAboveTree is a look beside a folder the tree lies in, such as for a ../go.work, which git can't answer.
	RuleAboveTree Rule = "AboveTree"
	// RuleOutside is a read anywhere else no rule leaves out.
	RuleOutside Rule = "Outside"
	// RuleProduct is a product whose declared inputs can't be read back, or that holds one whose can't.
	RuleProduct Rule = "Product"
	// RuleCache is a read of the build cache that is no product's.
	RuleCache Rule = "Cache"
	// RuleGoCache is a read of go's build cache, which holds what go compiled by what it was compiled from. No rule
	// leaves it out yet, so it's counted by itself.
	RuleGoCache Rule = "GoCache"
	// RuleThroughProcess is a look or a write by way of a link in /proc that leads back to a file system, such as
	// /proc/self/cwd, whose name doesn't tell which file it reached.
	RuleThroughProcess Rule = "ThroughProcess"
	// RuleFailed is a look that failed for a reason that doesn't say what is there.
	RuleFailed Rule = "Failed"
	// RuleMoved is a run that changed what its paths name.
	RuleMoved Rule = "Moved"
	// RuleNotWhole is a recording that lost or couldn't tell something.
	RuleNotWhole Rule = "NotWhole"
)

// A Refusal is one reason a run gets no receipt: the rule, the first path it was for, by which program, and how many
// paths it was for.
type Refusal struct {
	Rule  Rule   `json:"rule"`
	Path  string `json:"path"`
	By    string `json:"by,omitempty"`
	Paths int    `json:"paths"`
}
