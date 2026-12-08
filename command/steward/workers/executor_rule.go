package workers

import (
	"fmt"
	"path"
	"strings"
)

// executorRule is one executor rule of the base's executors.txt: the executor that runs for the paths it matches, and
// its glob.
type executorRule struct {
	executor string
	glob     string
}

// parseExecutorRules reads executors.txt's executor rules in file order, as run.py's executorMap reads them: each line
// whose first word isn't a comment, `mode`, a reads line's `reads` or an a-check exemption, its first two words. A rule
// line with no glob, or a glob that can't be matched, doesn't parse, since run.py reads no rule from it either (a line
// of one word stops its executorMap).
func parseExecutorRules(content []byte) ([]executorRule, error) {
	var rules []executorRule
	number := 0
	for line := range strings.Lines(string(content)) {
		number++
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") || fields[0] == "mode" || fields[0] == "reads" ||
			fields[0] == "a-check-exempt" {
			continue
		}
		if len(fields) < 2 {
			return nil, fmt.Errorf("line %d, %q, names an executor and no glob", number, strings.TrimSpace(line))
		}
		if _, matchError := path.Match(slashless(fields[1]), ""); matchError != nil {
			return nil, fmt.Errorf("line %d's glob %q can't be matched: %w", number, fields[1], matchError)
		}
		rules = append(rules, executorRule{executor: fields[0], glob: fields[1]})
	}
	return rules, nil
}

// firstExecutor is a path's executor: the first rule, in file order, whose glob fits it, as run.py's firstExecutor
// picks it, and "" when none does.
func firstExecutor(rules []executorRule, changedPath string) string {
	for _, rule := range rules {
		if fnmatch(rule.glob, changedPath) {
			return rule.executor
		}
	}
	return ""
}

// slash stands for / while a glob is matched: a byte no repository path holds, so path.Match's * runs past it.
const slash = "\x01"

// slashless is text with each / written as slash.
func slashless(text string) string {
	return strings.ReplaceAll(text, "/", slash)
}

// fnmatch is Python's fnmatch.fnmatchcase as the gate matches its globs: * and ? match any character, / included,
// matched through path.Match with / swapped for slash, as Plan's fnmatch matches them.
func fnmatch(pattern string, name string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == name
	}
	matched, matchError := path.Match(slashless(pattern), slashless(name))
	return matchError == nil && matched
}
