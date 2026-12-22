package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/internal/reads_lines"
	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
	"github.com/system-inc/adamic/go/internal/reads_lines/reads_glob"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// performanceFile is the measurements file every landing rewrites at adamic's root (#hed1mkb), so a tested tree never
// holds what the landed one does, and no unit may read it.
const performanceFile = "Performance.jsonc"

// readsRulesMessage is what the reads rules check's Failure says.
const readsRulesMessage = "a // Reads comment the gate and the planner read apart or that reaches the root's " +
	performanceFile + ", a " + performanceFile + " outside the root, or an allow line of " +
	reads_lines.ExecutorsPath + " without its why"

// checkReadsRules holds the change to the rules of run.py's reads guard (readsGuardFindings) beside the drift and the
// dead globs checkReads finds, each a red no allow line exempts:
//
//   - a // Reads comment whose glob Python's fnmatch and Go's path.Match read apart (readsGlobApart), on the
//     comment's line, since the gate would check one set of paths while the planner keys another;
//   - a comment that makes a reads line and reaches the root's Performance.jsonc: a contents glob that matches its
//     name, a bare * among them, or a generated list whose entries reach it or that the planner can't read, since it
//     keys the whole tree then. A paths comment passes by rule: it keys names alone, and the root's name is in every
//     tree once the file is seeded, so its key never moves on a landing;
//   - a Performance.jsonc the change adds, moves or edits anywhere but the root, where only the root's is the
//     landing's measurements;
//   - an allow line of the candidate's executors.txt without its package, its glob and its why, on its line, so it
//     never lands to become the base's.
//
// The comments are judged where they are written, never as the reads lines they make: a line no comment makes is
// red already in checkReads. The base's allow lines are the policy the change is judged by, read at the base as
// coverage reads its rules, and one there without its why is a base file that doesn't parse: the check can't run,
// so Plan ends refused, the gate's to fix and never the change's.
func checkReadsRules(judged judged) (outcome, error) {
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	baseExecutors, baseExecutorsError := executorsIn(judged.git, baseTree)
	if baseExecutorsError != nil {
		return outcome{}, baseExecutorsError
	}
	for _, written := range writtenAllowsIn(baseExecutors) {
		if !written.formed {
			return outcome{}, fmt.Errorf(
				"the base %s's %s:%d is an allow line without a package, a glob and why, so the policy the change is "+
					"judged by doesn't parse; fix it at the base, since a change can't fix the policy it is judged by",
				judged.base,
				reads_lines.ExecutorsPath,
				written.number,
			)
		}
	}
	found := outcome{message: readsRulesMessage}
	candidateExecutors, readError := os.ReadFile(
		filepath.Join(judged.root, filepath.FromSlash(reads_lines.ExecutorsPath)),
	)
	if readError != nil && !errors.Is(readError, os.ErrNotExist) {
		return outcome{}, readError
	}
	for _, written := range writtenAllowsIn(candidateExecutors) {
		if written.formed {
			continue
		}
		found.reds = append(found.reds, report.Finding{
			File: new(reads_lines.ExecutorsPath),
			Line: new(written.number),
			Rule: "ReadsAllowWithoutWhy",
			Message: "is an allow line without a package, a glob and why: write it `# allow: <package> <glob>: " +
				"<why>`, or delete it",
		})
	}
	comments, commentsError := reads_lines.Comments(judged.root)
	if commentsError != nil {
		return outcome{}, commentsError
	}
	entries, filesError := tracked.Files(judged.root)
	if filesError != nil {
		return outcome{}, filesError
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		files = append(files, entry.Path)
	}
	slices.Sort(files)
	for _, comment := range comments {
		red, judgeError := readsCommentRed(judged.root, files, comment)
		if judgeError != nil {
			return outcome{}, judgeError
		}
		if red != nil {
			found.reds = append(found.reds, *red)
		}
	}
	for _, changed := range judged.changes {
		if changed.CandidatePath == "" || changed.CandidatePath == performanceFile ||
			path.Base(changed.CandidatePath) != performanceFile {
			continue
		}
		found.reds = append(found.reds, report.Finding{
			File: new(changed.CandidatePath),
			Rule: "PerformanceOutsideRoot",
			Message: "is a " + performanceFile + " outside adamic's root, where only the root's is the landing's " +
				"measurements (#hed1mkb): move or rename it",
		})
	}
	return found, nil
}

// readsCommentRed is the red one // Reads comment holds, nil for none: a glob the gate and the planner read apart,
// whatever package it is in, or, for a comment that makes a reads line, a reach of the root's Performance.jsonc.
// files are root's tracked paths, sorted.
func readsCommentRed(root string, files []string, comment reads_lines.Comment) (*report.Finding, error) {
	finding := report.Finding{File: new(comment.File), Line: new(comment.Line)}
	if apart := readsGlobApart(comment.Declaration.Glob); apart != "" {
		finding.Rule = "ReadsGlobApart"
		finding.Message = fmt.Sprintf(
			"`%s` holds %s: write the glob so both read it alike, since no allow exempts it",
			comment.Declaration.Comment(),
			apart,
		)
		return &finding, nil
	}
	// A comment in no package makes no line, so no unit's key holds what it names.
	if comment.Package == "" {
		return nil, nil
	}
	switch comment.Declaration.Mode {
	case reads_comment.Paths:
		// Names alone, and the root's name is in every tree once the file is seeded, so the key never moves on a
		// landing (Planning's ruling on #r2a9vd4).
		return nil, nil
	case reads_comment.Contents, reads_comment.Imports:
		if !reads_glob.Match(comment.Declaration.Glob, performanceFile) {
			return nil, nil
		}
		finding.Rule = "ReadsPerformance"
		finding.Message = fmt.Sprintf(
			"`%s` matches %s, which every landing rewrites at adamic's root, so no unit may read it (#hed1mkb): "+
				"narrow the glob so it can't match the root's %s",
			comment.Declaration.Comment(),
			performanceFile,
			performanceFile,
		)
		return &finding, nil
	case reads_comment.Generated:
		reach, readable, reachError := generatedReach(root, files, comment.Declaration.Glob)
		if reachError != nil {
			return nil, reachError
		}
		if !readable {
			finding.Rule = "ReadsGeneratedUnbounded"
			finding.Message = fmt.Sprintf(
				"`%s` names a list loom's planner can't read as go/command/steward/policy/generated_test.go decodes "+
					"it (untracked, or "+
					"not strict JSON of its shape), so it keys the whole tree, %s among it, which every landing "+
					"rewrites at adamic's root (#hed1mkb): make the list tracked and strict",
				comment.Declaration.Comment(),
				performanceFile,
			)
			return &finding, nil
		}
		reaches := slices.Contains(reach.paths, performanceFile) ||
			slices.ContainsFunc(reach.unders, func(under string) bool {
				return strings.HasPrefix(performanceFile, under)
			})
		if !reaches {
			return nil, nil
		}
		finding.Rule = "ReadsPerformance"
		finding.Message = fmt.Sprintf(
			"`%s` names a list whose entries reach %s, which every landing rewrites at adamic's root, so no unit may "+
				"read it (#hed1mkb): drop the entry that reaches it",
			comment.Declaration.Comment(),
			performanceFile,
		)
		return &finding, nil
	}
	return nil, nil
}

// readsGlobApart is what in glob Python's fnmatch.fnmatchcase, which run.py matches with, and Go's path.Match, which
// reads_glob.Match and loom's planner (planner/reads.go fnmatch) match through, read apart, or "" when they read it
// alike, as run.py's readsGlobApart says it: a class opening [! or [^, which Python negates on ! and Go on ^; a
// backslash, which Python reads as itself and Go as an escape; or a [ opening no class path.Match can read (a character
// or a lo-hi range, or more, no end of one a - or a ], then a ]), which Python matches as itself and Go as nothing.
func readsGlobApart(glob string) string {
	if strings.Contains(glob, "[!") || strings.Contains(glob, "[^") {
		return "a class opening [! or [^, which Python's fnmatch and Go's path.Match negate on different characters"
	}
	if strings.Contains(glob, `\`) {
		return "a backslash, which Python's fnmatch reads as itself and Go's path.Match as an escape"
	}
	// By character, as Python reads the glob, so a character of several bytes is one item of a class.
	characters := []rune(glob)
	for opening := slices.Index(characters, '['); opening >= 0; {
		position, ranges := opening+1, 0
		for position < len(characters) && (characters[position] != ']' || ranges == 0) {
			ranged := position+1 < len(characters) && characters[position+1] == '-'
			if characters[position] == '-' || characters[position] == ']' ||
				ranged && (position+2 >= len(characters) || characters[position+2] == '-' ||
					characters[position+2] == ']') {
				break
			}
			if ranged {
				position += 3
			} else {
				position++
			}
			ranges++
		}
		if position >= len(characters) || characters[position] != ']' || ranges == 0 {
			return "a [ opening no class Go's path.Match can read, which Python's fnmatch matches as itself and Go " +
				"as nothing"
		}
		next := slices.Index(characters[position+1:], '[')
		if next < 0 {
			break
		}
		opening = position + 1 + next
	}
	return ""
}

// generatedListReach is what a test that walks a generated list's entries reads: the list itself and each path it
// names, and each under, a directory every path below it starts with.
type generatedListReach struct {
	paths  []string
	unders []string
}

// generatedListShape is a generated.json as loom's planner decodes it (planner/reads.go generatedList), the shape
// go/command/steward/policy/generated_test.go's checkGenerated holds the list to, decoded strictly, so a field the
// planner doesn't know reads as a list it can't read.
type generatedListShape struct {
	MaximumFiles int `json:"maxFiles"`
	Files        []struct {
		Path         string   `json:"path"`
		Under        string   `json:"under"`
		Suffix       string   `json:"suffix"`
		Command      []string `json:"command"`
		MaximumBytes int64    `json:"maxBytes"`
	} `json:"files"`
}

// generatedReach is what the generated list at listPath reaches in the checkout at root, as loom's planner keys a
// generated reads line (planner/reads.go generatedReads) and run.py's generatedReach reads it: the list and each
// path it names, tracked or not, and each under. readable is false when the planner can't read the list and keys the
// whole tree instead: not among files, root's tracked paths sorted, missing from the checkout, not strict JSON of its
// shape, an entry naming both a path and an under or neither, a path that isn't clean inside the tree, or an under
// that isn't a clean directory ending in a slash. A list the checkout holds but can't be read is an error, never
// a reach.
func generatedReach(root string, files []string, listPath string) (generatedListReach, bool, error) {
	if _, isTracked := slices.BinarySearch(files, listPath); !isTracked {
		return generatedListReach{}, false, nil
	}
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(listPath)))
	if errors.Is(readError, os.ErrNotExist) {
		return generatedListReach{}, false, nil
	}
	if readError != nil {
		return generatedListReach{}, false, readError
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var declared generatedListShape
	if decoder.Decode(&declared) != nil || decoder.More() {
		return generatedListReach{}, false, nil
	}
	clean := func(name string) bool {
		return name != "" && path.Clean(name) == name && !path.IsAbs(name) && name != ".." &&
			!strings.HasPrefix(name, "../")
	}
	reach := generatedListReach{paths: []string{listPath}}
	for _, entry := range declared.Files {
		switch {
		case (entry.Path == "") == (entry.Under == ""):
			return generatedListReach{}, false, nil
		case entry.Path != "":
			if !clean(entry.Path) {
				return generatedListReach{}, false, nil
			}
			reach.paths = append(reach.paths, entry.Path)
		default:
			if !strings.HasSuffix(entry.Under, "/") || entry.Under == "./" ||
				!clean(strings.TrimSuffix(entry.Under, "/")) {
				return generatedListReach{}, false, nil
			}
			reach.unders = append(reach.unders, entry.Under)
		}
	}
	return reach, true, nil
}
