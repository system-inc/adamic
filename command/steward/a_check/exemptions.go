package a_check

import (
	"fmt"
	"path"
	"strings"
)

// exemptionWord starts an exemption line of executors.txt: `a-check-exempt <glob>`, a glob of .a files that aren't
// Adamic programs.
const exemptionWord = "a-check-exempt"

// parseExemptions reads the globs of executors.txt's exemption lines, in file order, as run.py's executorMap reads
// them, and leaves every other line to the steps it is theirs. An exemption line that isn't the word and one glob, or
// whose glob can't be matched, doesn't parse, since what it exempts would be unsaid.
func parseExemptions(content []byte) ([]string, error) {
	var globs []string
	number := 0
	for line := range strings.Lines(string(content)) {
		number++
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != exemptionWord {
			continue
		}
		if len(fields) != 2 {
			return nil, fmt.Errorf("line %d, %q, isn't %s and one glob", number, strings.TrimSpace(line),
				exemptionWord)
		}
		if _, matchError := path.Match(slashless(fields[1]), ""); matchError != nil {
			return nil, fmt.Errorf("line %d's glob %q can't be matched: %w", number, fields[1], matchError)
		}
		globs = append(globs, fields[1])
	}
	return globs, nil
}

// exemptedBy is the first of globs that matches program, "" when none does.
func exemptedBy(globs []string, program string) string {
	for _, glob := range globs {
		if fnmatch(glob, program) {
			return glob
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
// matched through path.Match with / swapped for slash, as Plan's and Workers' fnmatch match them.
func fnmatch(pattern string, name string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == name
	}
	matched, matchError := path.Match(slashless(pattern), slashless(name))
	return matchError == nil && matched
}
