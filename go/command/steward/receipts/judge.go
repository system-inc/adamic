package receipts

import (
	"cmp"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// A judging is one run being judged: what it asked so far, and why it gets no receipt.
type judging struct {
	job       *Job
	run       *Run
	questions Questions
	refusals  map[Rule]*Refusal
	unfolded  map[string]bool
}

// Judge is what run asked of job's tree, and every rule that gives it no receipt, none when it gets one. Each look is
// held to what the table answers at the run's own tree, so a receipt never answers for something the run didn't see.
// Every receipt asks what each .gitattributes holds, since they decide which bytes git writes for a file it holds.
func (job *Job) Judge(run *Run) (Questions, []Refusal) {
	job.ready()
	judged := &judging{job, run, Questions{}, map[Rule]*Refusal{}, map[string]bool{}}
	for name := range job.Table.entries {
		if path.Base(name) == ".gitattributes" {
			judged.asks(QuestionContent, name, "")
		}
	}
	if run.Moved != "" {
		judged.refuse(RuleMoved, run.Moved, "")
	}
	looks := slices.SortedFunc(maps.Keys(run.sights), func(one lookAt, other lookAt) int {
		return cmp.Or(strings.Compare(one.Path, other.Path), cmp.Compare(btoi(one.Itself), btoi(other.Itself)))
	})
	for _, look := range looks {
		judged.look(look, run.sights[look])
	}
	refusals := []Refusal{}
	for _, rule := range slices.Sorted(maps.Keys(judged.refusals)) {
		refusals = append(refusals, *judged.refusals[rule])
	}
	return judged.questions, refusals
}

func btoi(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (judged *judging) refuse(rule Rule, name string, by string) {
	if held := judged.refusals[rule]; held != nil {
		held.Paths++
		return
	}
	judged.refusals[rule] = &Refusal{Rule: rule, Path: name, By: by, Paths: 1}
}

// asks adds a question, and refuses it where something in the job wrote what it asks about: the file, or, of a folder,
// anything tracked in it.
func (judged *judging) asks(kind QuestionKind, relative string, by string) {
	judged.questions[Question{kind, relative}] = true
	job := judged.job
	spoiled := job.written[relative]
	switch kind {
	case QuestionUnder:
		spoiled = spoiled || job.writtenBelow[relative]
	case QuestionNames:
		spoiled = spoiled || job.writtenBelow[relative] &&
			slices.ContainsFunc(job.Table.names[relative], func(name string) bool {
				return job.written[path.Join(relative, name[:strings.LastIndex(name, " ")])]
			})
	}
	if spoiled {
		judged.refuse(RuleWroteTracked, relative, by)
	}
}

// look judges one path the run looked at, in the tree or out of it.
func (judged *judging) look(at lookAt, seen *sight) {
	relative, isInside := within(at.Path, judged.job.Root)
	if !isInside {
		judged.outside(at.Path, seen)
		return
	}
	if judged.job.isRepositorys(relative) {
		// Whether a folder holds a repository is the tree's own shape: its root does, and each submodule.
		isRepository := path.Base(relative) == ".git" && judged.job.Table.repositories[path.Dir(relative)]
		if isRepository && (seen.Listed || seen.Failed != "" || seen.Missing) || !isRepository && !seen.Missing {
			judged.refuse(RuleGit, relative, seen.By)
		}
		return
	}
	landed := judged.job.Table.Land(relative, !at.Itself)
	for _, link := range landed.links {
		judged.asks(QuestionContent, link, seen.By)
	}
	if landed.outside != "" {
		name := landed.outside
		if !path.IsAbs(name) {
			name = path.Join(judged.job.Root, name)
		}
		judged.outside(name, seen)
		return
	}
	judged.inside(landed.at, seen)
}

// inside judges a look that came to relative, a path of the tree with no link left to follow.
func (judged *judging) inside(relative string, seen *sight) {
	job := judged.job
	if seen.Failed != "" {
		judged.refuse(RuleFailed, relative+": "+seen.Failed, seen.By)
		return
	}
	kind := job.Table.Kind(relative)
	isStrange := !judged.run.isOwn(path.Join(job.Root, relative)) &&
		slices.Contains(job.strangers[path.Dir(relative)], relative)
	if kind == EntryNothing && (seen.Exists || seen.Unsure && isStrange) {
		rule := RuleUntracked
		if slices.Contains(strings.Split(relative, "/"), "node_modules") {
			rule = RuleNodeModules
		}
		judged.refuse(rule, relative, seen.By)
		return
	}
	if seen.Missing && (kind != EntryNothing || isStrange) || seen.Folder && kind != EntryFolder ||
		seen.Link && kind != EntryLink || seen.NotFolder && kind == EntryFolder {
		judged.refuse(RuleSawOtherwise, relative, seen.By)
		return
	}
	if seen.Content && kind != EntryFolder {
		judged.asks(QuestionContent, relative, seen.By)
	} else {
		judged.asks(QuestionThere, relative, seen.By)
	}
	if !seen.Listed {
		return
	}
	judged.asks(QuestionNames, relative, seen.By)
	for _, child := range job.strangers[relative] {
		if !judged.run.isOwn(path.Join(job.Root, child)) {
			judged.refuse(RuleListedUntracked, child, seen.By)
			break
		}
	}
}

// productPlace matches a product's folder in the cache, by its key, and what is in it, and cacheRecord the records the
// cache keeps of its products, which say where one is and never what it holds.
var (
	productPlace = regexp.MustCompile(`^local/([0-9a-f]{64})(/.*)?$`)
	cacheRecord  = regexp.MustCompile(`^(local|local/[0-9a-f]{64}\.(json|lock)|[0-9a-f]{64}(\.reads|\.lock)?)$`)
)

// outside judges a look outside the tree.
func (judged *judging) outside(name string, seen *sight) {
	job := judged.job
	if relative, isInside := within(name, job.Root); isInside {
		judged.inside(relative, seen)
		return
	}
	if name == judged.run.Program || underAny(name, job.Machine) {
		// The key answers for the test's own code, and the machine's match for the rest.
		return
	}
	if relative, isCache := within(name, job.Cache); isCache {
		switch found := productPlace.FindStringSubmatch(relative); {
		case found != nil:
			// A product that wasn't there was built, and its build asked what it's made from.
			if seen.Exists {
				judged.unfold(found[1], seen.By)
			}
		case relative == "." || cacheRecord.MatchString(relative) || !seen.Exists && !seen.Unsure:
		default:
			judged.refuse(RuleCache, relative, seen.By)
		}
		return
	}
	if _, isAbove := within(job.Root, name); isAbove && !seen.Listed && seen.Failed == "" {
		// The tree lies in it, so it's a folder and it's there.
		return
	}
	if slices.Contains(job.Temporary, name) && !seen.Listed || seen.Made && !seen.Exists {
		return
	}
	if _, isBeside := within(job.Root, path.Dir(name)); isBeside && !underAny(name, job.Temporary) {
		judged.refuse(RuleAboveTree, name, seen.By)
		return
	}
	judged.refuse(RuleOutside, name, seen.By)
}
