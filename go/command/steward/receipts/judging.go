package receipts

import (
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
	spoiled := job.isWritten(relative)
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

// write judges a write by of name. What the run then finds there is its own, so a tracked file is no longer what the
// tree holds. One the tree doesn't hold could only be made in the folder it was made in, through the links on the way,
// so those are asked: in a tree without them the write fails.
func (judged *judging) write(name string, by string) {
	job := judged.job
	if job.isUntold(name) {
		judged.refuse(RuleThroughProcess, name, by)
		return
	}
	relative, isInside := within(name, job.Root)
	if !isInside || job.isRepositorys(relative) {
		return
	}
	landed := job.Table.Land(relative, false)
	for _, link := range landed.links {
		judged.asks(QuestionContent, link, by)
	}
	switch {
	case landed.outside != "":
	case job.Table.Kind(landed.at) != EntryNothing:
		judged.refuse(RuleWroteTracked, landed.at, by)
	default:
		judged.missing(landed.at, &sight{By: by})
	}
}

// look judges one path the run looked at, in the tree or out of it.
func (judged *judging) look(at lookAt, seen *sight) {
	relative, isInside := within(at.Path, judged.job.Root)
	if !isInside {
		judged.outside(at, seen)
		return
	}
	if judged.job.isRepositorys(relative) {
		judged.repository(relative, seen)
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
		judged.outside(lookAt{name, at.Itself}, seen)
		return
	}
	judged.inside(landed.at, seen)
}

// repository judges a look at a repository's own files. Whether a folder holds one is the tree's own shape: its root
// does, and each submodule. So a look for the .git of a folder asks which it is, and so does one for something in the
// .git of a folder that has none. What is in one that is there, and what isn't, is the job's doing and no tree's, so a
// look at that is refused, whether it found anything or not.
func (judged *judging) repository(relative string, seen *sight) {
	above, below, _ := strings.Cut("/"+relative+"/", "/.git/")
	landed := judged.job.Table.Land(strings.TrimPrefix(above+"/", "/"), true)
	for _, link := range landed.links {
		judged.asks(QuestionContent, link, seen.By)
	}
	kind := judged.job.Table.Kind(landed.at)
	isRepository := landed.outside == "" && judged.job.Table.repositories[landed.at]
	isInRepository := isRepository && below != ""
	isFound := !seen.Missing && !seen.NotFolder
	// One that wasn't there for this run and that something else in the job made may have been there for a part of it.
	isMade := !isFound && judged.job.Wrote[path.Join(judged.job.Root, relative)] != ""
	if landed.outside != "" || isInRepository || isRepository != isFound || isMade ||
		isFound && (seen.Listed || seen.Failed != "") || seen.NotFolder && kind == EntryFolder {
		judged.refuse(RuleGit, relative, seen.By)
		return
	}
	switch {
	case kind != EntryFolder:
		judged.missing(landed.at, seen)
	case landed.at != ".":
		judged.asks(QuestionRepository, landed.at, seen.By)
	}
}

// missing judges a look for relative, which the tree holds nothing at. It asks where the look ended, at the first part
// that is no folder, and what the folder is that part was looked for in: were either anything else, a link that leads
// on among them, the look could find something, or fail otherwise.
func (judged *judging) missing(relative string, seen *sight) {
	stop, folder := judged.job.Table.Stop(relative)
	kind := judged.job.Table.Kind(stop)
	if seen.Missing && kind != EntryNothing || seen.NotFolder && kind == EntryNothing {
		judged.refuse(RuleSawOtherwise, relative+": the run saw "+seen.String()+", and git holds "+string(kind)+" at "+
			stop, seen.By)
		return
	}
	if folder != "." {
		judged.asks(QuestionThere, folder, seen.By)
	}
	judged.asks(QuestionThere, stop, seen.By)
}

// inside judges a look that came to relative, a path of the tree with no link left to follow.
func (judged *judging) inside(relative string, seen *sight) {
	job := judged.job
	if seen.Failed != "" {
		judged.refuse(RuleFailed, relative+": "+seen.Failed, seen.By)
		return
	}
	kind := job.Table.Kind(relative)
	isStrange := job.isStrange(judged.run, relative)
	if kind == EntryNothing {
		stop, _ := job.Table.Stop(relative)
		isStrange = isStrange || job.isStrange(judged.run, stop)
	}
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
		held := "git holds " + string(kind)
		if kind == EntryNothing {
			held = "the job held something there that git doesn't"
		}
		judged.refuse(RuleSawOtherwise, relative+": the run saw "+seen.String()+", and "+held, seen.By)
		return
	}
	switch {
	case kind == EntryNothing:
		judged.missing(relative, seen)
	case seen.Content && kind != EntryFolder:
		judged.asks(QuestionContent, relative, seen.By)
	default:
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

// outside judges a look outside the tree, or one a link of the tree led out of it.
func (judged *judging) outside(at lookAt, seen *sight) {
	job, name := judged.job, at.Path
	if isThroughProcess(name, at.Itself) {
		judged.refuse(RuleThroughProcess, name, seen.By)
		return
	}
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
	if job.GoCache != "" && underAny(name, []string{job.GoCache}) {
		judged.refuse(RuleGoCache, name, seen.By)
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

// goModuleFiles are the files that say which modules go builds with. A product that names its modules is asked every
// one of the tree's whole, since which it reaches is go's to work out, and the check runs nothing.
var goModuleFiles = map[string]bool{"go.mod": true, "go.sum": true, "go.work": true, "go.work.sum": true}

// unfold asks what the product kept under key was made from, by what it declares, in place of working its key out
// again: its files, its folders whole, the files of its modules, and the same of each product it holds. Its flags and
// its tools' reports are the run's own words. A hash among them is of something the run read itself, since it made the
// declaration, but for a product it holds, whose key is a hash of tree files and is unfolded in its place.
//
// A go build's files are what go listed, and a file added to one of its folders is a new one, so it is asked those
// folders' names too.
func (judged *judging) unfold(key string, by string) {
	if judged.unfolded[key] {
		return
	}
	judged.unfolded[key] = true
	product, isKnown := judged.job.Products[key]
	if !isKnown {
		judged.refuse(RuleProduct, key, by)
		return
	}
	table := judged.job.Table
	isGo := strings.HasPrefix(product.Name, "go build ") || strings.HasPrefix(product.Name, "go test ")
	for _, declared := range product.Files {
		landed := table.Land(declared, true)
		for _, link := range landed.links {
			judged.asks(QuestionContent, link, by)
		}
		switch {
		case landed.outside != "" || table.Kind(landed.at) == EntryNothing:
			judged.refuse(RuleProduct, product.Name+" declares "+declared+", which git doesn't hold", by)
		case table.Kind(landed.at) == EntryFolder:
			judged.asks(QuestionUnder, landed.at, by)
		default:
			judged.asks(QuestionContent, landed.at, by)
			if isGo {
				judged.asks(QuestionNames, path.Dir(landed.at), by)
			}
		}
	}
	if product.NamesModules {
		for name := range table.entries {
			if goModuleFiles[path.Base(name)] && table.Kind(name) == EntryFile {
				judged.asks(QuestionContent, name, by)
			}
		}
	}
	for _, flag := range product.Flags {
		held, isHeld := strings.CutPrefix(flag, "product ")
		if !isHeld {
			continue
		}
		judged.unfold(held[strings.LastIndex(held, " ")+1:], by)
	}
}
