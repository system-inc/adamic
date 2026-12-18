package executors

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// ExemptionWord starts an exemption line of executors.txt, `a-check-exempt <glob>`: a glob of .a files that aren't
// Adamic programs, which no a-check runs for. It is no executor, so an exemption is never a rule.
const ExemptionWord = "a-check-exempt"

// HistoryPrefix starts a history line of executors.txt, `# renames-history: <glob>: <why>`: a glob of files that name
// the paths of their day on purpose (a recording of a past tree, measured data, a planted fixture), whose hits verify's
// Renames step counts and never fails on, and why. The step reads it as the change records it, and a change that
// excuses its own stale names is held by the review of its guarded paths on Loom's integrate road. It is a comment to
// every other reader of the file (run.py's executorMap, Loom's planner), as an allow-launch line is, so none of them
// reads it as a rule.
const HistoryPrefix = "# renames-history:"

// modes are the words a `mode` line of executors.txt may say: enforce and report are coverage's, and guard-reads turns
// on the reads guard.
var modes = []string{"enforce", "report", "guard-reads"}

// Policy is what the steps read of an executors.txt: its executor rules, its exemptions and its history globs, each in
// file order, and the modes its `mode` lines say.
type Policy struct {
	Rules      []Rule
	Exemptions []string
	History    []string
	Modes      map[string]bool
}

// Parse reads an executors.txt's content as run.py's executorMap reads it: each line whose first word isn't a
// comment's #, `mode` or a reads line's `reads` is a rule, its executor and its glob, an exemption when the executor
// is ExemptionWord. A history line (HistoryPrefix) is read for its glob; other comments, allow and allow-launch lines
// among them, are read by the checks they are theirs.
//
// A file that says nothing sure doesn't parse, since the gate then has no policy to judge by, and a change that holds
// one is its own red, for the change to fix: a rule or exemption line that isn't its word and one glob, which run.py's
// executorMap crashes on or reads only in part; a glob path.Match can't read, which would match nothing; a `mode` line
// that isn't one known mode; and `mode enforce` beside `mode report`.
func Parse(content []byte) (Policy, error) {
	policy := Policy{Modes: map[string]bool{}}
	number := 0
	for line := range strings.Lines(string(content)) {
		number++
		fields := strings.Fields(line)
		place := fmt.Sprintf("%s:%d", reads_lines.ExecutorsPath, number)
		switch {
		case strings.HasPrefix(strings.TrimSpace(line), HistoryPrefix):
			glob, historyError := historyGlob(strings.TrimSpace(line))
			if historyError != nil {
				return Policy{}, fmt.Errorf("%s holds %q, %w", place, strings.TrimSpace(line), historyError)
			}
			policy.History = append(policy.History, glob)
		case len(fields) == 0 || strings.HasPrefix(fields[0], "#") || reads_lines.IsReadsLine(line):
			// A blank line, a comment, an allow or allow-launch line, or a reads line, none of them a rule.
		case fields[0] == "mode":
			if len(fields) != 2 || !slices.Contains(modes, fields[1]) {
				return Policy{}, fmt.Errorf(
					"%s holds %q, not a mode line: a mode line is `mode` and one of %s",
					place,
					strings.TrimSpace(line),
					strings.Join(modes, ", "),
				)
			}
			policy.Modes[fields[1]] = true
		case len(fields) != 2 && fields[0] == ExemptionWord:
			return Policy{}, fmt.Errorf(
				"%s holds %q, not an exemption: an exemption is %s and one glob, two words",
				place,
				strings.TrimSpace(line),
				ExemptionWord,
			)
		case len(fields) != 2:
			return Policy{}, fmt.Errorf(
				"%s holds %q, not a rule: a rule is an executor and one glob, two words",
				place,
				strings.TrimSpace(line),
			)
		default:
			if matchError := matchable(fields[1]); matchError != nil {
				return Policy{}, fmt.Errorf("%s's glob %q can't be matched: %w", place, fields[1], matchError)
			}
			if fields[0] == ExemptionWord {
				policy.Exemptions = append(policy.Exemptions, fields[1])
				continue
			}
			policy.Rules = append(policy.Rules, Rule{Executor: fields[0], Glob: fields[1]})
		}
	}
	if policy.Modes["enforce"] && policy.Modes["report"] {
		return Policy{}, fmt.Errorf(
			"%s says both `mode enforce` and `mode report`, so whether coverage fails is unsaid",
			reads_lines.ExecutorsPath,
		)
	}
	return policy, nil
}

// historyGlob is a history line's glob, which must be one word path.Match can read, followed by a colon and why.
func historyGlob(line string) (string, error) {
	glob, why, found := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, HistoryPrefix)), ": ")
	switch {
	case !found || glob == "" || strings.ContainsAny(glob, " \t") || strings.TrimSpace(why) == "":
		return "", fmt.Errorf("not a history line: a history line is `%s <glob>: <why>`", HistoryPrefix)
	case matchable(glob) != nil:
		return "", fmt.Errorf("whose glob %q can't be matched: %w", glob, matchable(glob))
	}
	return glob, nil
}

// FirstExecutor is a path's executor: the first rule, in file order, whose glob matches it, as run.py's firstExecutor
// picks it, and "" when none does.
func (policy Policy) FirstExecutor(changedPath string) string {
	for _, rule := range policy.Rules {
		if Match(rule.Glob, changedPath) {
			return rule.Executor
		}
	}
	return ""
}

// Names says some rule gives a glob to executor, so a change to executors.txt itself runs it, as run.py's cover runs
// every executor the rules name, and the rules can't quietly lose a path.
func (policy Policy) Names(executor string) bool {
	return slices.ContainsFunc(policy.Rules, func(rule Rule) bool { return rule.Executor == executor })
}

// ExemptedBy is the first exemption glob that matches programPath, "" when none does.
func (policy Policy) ExemptedBy(programPath string) string {
	for _, glob := range policy.Exemptions {
		if Match(glob, programPath) {
			return glob
		}
	}
	return ""
}

// HistoryBy is the first history glob that matches file, "" when none does.
func (policy Policy) HistoryBy(file string) string {
	for _, glob := range policy.History {
		if Match(glob, file) {
			return glob
		}
	}
	return ""
}

// Enforced says coverage fails a change on a path no package or rule covers: true unless a `mode report` line says it
// records them without failing.
func (policy Policy) Enforced() bool {
	return !policy.Modes["report"]
}
