package skip_census

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// reviewLanePackage is the review lane's package, whose TestReviewPrograms may skip awaiting a task by its own words.
const reviewLanePackage = modulePrefix + "go/tests/oracle"

// reviewLane says a skip is the review lane's own test: TestReviewPrograms in the oracle package.
func reviewLane(importPath string, test string) bool {
	return importPath == reviewLanePackage && strings.HasPrefix(test, "TestReviewPrograms")
}

// ruleCovers says a rule row (Packages and Subtest) classes this skip: the skip is the row's subtest directly under a
// top-level test (never a deeper one), its package directory is one the row names, and its output says the row's
// message. A row with no subtest, no packages or no readable message covers nothing, so a rule row fails closed.
func ruleCovers(row Row, directory string, test string, output string) bool {
	if row.Subtest == "" {
		return false
	}
	parts := strings.Split(test, "/")
	if len(parts) != 2 || parts[1] != row.Subtest {
		return false
	}
	if !slices.ContainsFunc(row.Packages, func(pattern string) bool { return directoryUnder(directory, pattern) }) {
		return false
	}
	literal, unquoteError := strconv.Unquote(row.Message)
	return unquoteError == nil && literal != "" && templateMatches(literal, output)
}

// directoryUnder is a package directory held to a row's pattern: the directory itself, or with a trailing "/..." that
// directory and everything below it.
func directoryUnder(directory string, pattern string) bool {
	if prefix, isTree := strings.CutSuffix(pattern, "/..."); isTree {
		return prefix != "" && (directory == prefix || strings.HasPrefix(directory, prefix+"/"))
	}
	return pattern != "" && directory == pattern
}

// templateMatches holds a skip's output to a message literal with %s and %d directives, any other failing closed:
// each %s is one word and each %d a number, and the rest is the literal's own text.
func templateMatches(literal string, output string) bool {
	var pattern strings.Builder
	for index := 0; index < len(literal); index++ {
		if literal[index] != '%' {
			pattern.WriteString(regexp.QuoteMeta(literal[index : index+1]))
			continue
		}
		index++
		switch {
		case index < len(literal) && literal[index] == 's':
			pattern.WriteString(`\S+`)
		case index < len(literal) && literal[index] == 'd':
			pattern.WriteString(`[+-]?[0-9]+`)
		default:
			return false
		}
	}
	matched, matchError := regexp.MatchString(pattern.String(), output)
	return matchError == nil && matched
}

// unmet says why a conditional row doesn't hold for this skip, "" when it does or has no condition: a platform
// condition the run's platform isn't among, or a sibling with no pass in the run.
func unmet(row Row, importPath string, platform string, passed map[string]bool) string {
	if !conditional(row) {
		return ""
	}
	if row.Class != ClassNotApplicable {
		return fmt.Sprintf("row %s carries a condition but is class %q, not not-applicable", row.Id, row.Class)
	}
	if len(row.Platforms) > 0 && !slices.Contains(row.Platforms, platform) {
		return fmt.Sprintf("not-applicable only on %s, and this run is on %s", strings.Join(row.Platforms, ", "),
			platform)
	}
	for _, sibling := range row.Siblings {
		if !passed[importPath+"/"+sibling] {
			return fmt.Sprintf("its sibling %s, which runs the work it leaves, has no pass in this run", sibling)
		}
	}
	return ""
}

// declaredReason is a row's skip reason when the census can hold a skip's output to it: a string literal whose only
// directives are %d, which skipReasonMatches reads. Other rows match by name alone.
func declaredReason(row Row) (string, bool) {
	literal, unquoteError := strconv.Unquote(row.Message)
	if unquoteError != nil || literal == "" || strings.Count(literal, "%") != strings.Count(literal, "%d") {
		return "", false
	}
	return literal, true
}

// skipReasonMatches says a skip's output says a row's reason: the literal itself, or with each %d a number, since a
// Skipf's number changes the message, not the site.
func skipReasonMatches(literal string, output string) bool {
	if strings.Contains(output, literal) {
		return true
	}
	if !strings.Contains(literal, "%d") {
		return false
	}
	pattern := strings.ReplaceAll(regexp.QuoteMeta(literal), "%d", "[+-]?[0-9]+")
	// Ignored: QuoteMeta leaves no pattern that doesn't compile, and one that didn't would match nothing.
	matched, _ := regexp.MatchString(pattern, output)
	return matched
}
