package skipcensus

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// CheckLog lists every named skip, fails closed on unknown/ambiguous skips, and
// rejects required inputs. Package-level [no test files] events are not tests.
// The skip reason disambiguates multiple sites in one enclosing test; line numbers
// are diagnostic only, so historical logs remain usable when source lines move.
func CheckLog(input io.Reader, output io.Writer, rows []Row) error {
	return CheckLogAwaiting(input, output, rows, nil)
}

// Landed says whether a branch is on main. An error means it can't be told, which fails the check closed.
type Landed func(branch string) (bool, error)

var awaitedBranch = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// A skip with no row whose message says what it awaits is pending by its own words (@system_adamic, Oct 8: a skip
// naming the branch it awaits never fails the gate, and it expires): 'awaits <branch>: <reason>' is checked against
// main like any pending row. 'awaits #<task>: <reason>' (no branch yet, only a task) can't be checked on a gate box,
// so it is accepted only from the review lane's own tests; the Mac-side review census pages integration once the
// task is Done and the program still skips.
var awaitsInOutput = regexp.MustCompile(`awaits (#[0-9a-z]{6,9}|[A-Za-z0-9][A-Za-z0-9._/-]*): \S`)

// reviewLane is the review lane's own test: TestReviewPrograms in Adamic's oracle package, which is at internal/oracle and,
// once the tree is in one layout, at go/tests/oracle.
func reviewLane(pkg, test string) bool {
	return (pkg == "github.com/system-inc/adamic/internal/oracle" || pkg == "github.com/system-inc/adamic/go/tests/oracle") && strings.HasPrefix(test, "TestReviewPrograms")
}

// checkPending holds a pending row to its reason: it names the branch it awaits, and its skip message says so,
// as "awaits <branch>" or "dependency: <branch>" (@system_adamic, Oct 8: internal/oracle's TestEntriesAcceptance
// skips with "acceptance dependency: codex/step12-entries-fixtures 8d864f9c", the same pending reason).
func checkPending(row Row) error {
	if !awaitedBranch.MatchString(row.Awaits) {
		return fmt.Errorf("a pending skip names the branch it awaits")
	}
	literal, err := strconv.Unquote(row.Message)
	if err != nil {
		literal = row.Message
	}
	if !strings.Contains(literal, "awaits "+row.Awaits) && !strings.Contains(literal, "dependency: "+row.Awaits) {
		return fmt.Errorf("a pending skip's message says %q", "awaits "+row.Awaits)
	}
	return nil
}

// CheckLogAwaiting is CheckLog with pending skips (@system_adamic, Oct 8): a skip that waits on another
// branch passes while that branch is off main and fails the moment it lands and the test still skips, so a
// skip can't outlive its reason. Every pending skip is listed by name. Without landed, a pending skip can't
// be checked and counts as unclassified.
func CheckLogAwaiting(input io.Reader, output io.Writer, rows []Row, landed Landed) error {
	return CheckLogOn(input, output, rows, landed, runtime.GOOS)
}

// CheckLogOn is CheckLogAwaiting for a log whose tests ran on platform, a GOOS value that rows with platforms are
// held to. The whole log is read before any skip is classed, because a sibling's pass can come after the skip.
func CheckLogOn(input io.Reader, output io.Writer, rows []Row, landed Landed, platform string) error {
	type logEvent struct{ Action, Package, Test, Output string }
	var events []logEvent
	passed := map[string]bool{}
	lastPass := map[string]int{}
	decoder := json.NewDecoder(input)
	for {
		var event logEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("test log: %w", err)
		}
		switch event.Action {
		case "output", "skip":
			events = append(events, event)
		case "pass":
			passed[event.Package+"/"+event.Test] = true
			// Where the test's last pass falls among the classed events: a skip before it is covered.
			lastPass[event.Package+"/"+event.Test] = len(events)
		}
	}
	messages := map[string]string{}
	required, unknown, total, pending, overdue, covered := 0, 0, 0, 0, 0, 0
	for position, event := range events {
		k := event.Package + "/" + event.Test
		if event.Action == "output" {
			messages[k] += event.Output
			continue
		}
		if event.Action != "skip" || event.Test == "" {
			continue
		}
		total++
		// A skip followed by a real pass of the same test in the same record is covered (@system_adamic, Oct 9 14:44Z, on
		// main 20d538c0's 36 TestWASIUnit skips from a runner lacking its toolchain, each passed in a later attempt): a merged
		// record is one tree's inputs, and the test's last real verdict is what it proved. A skip with no later pass is classed.
		if last, ok := lastPass[k]; ok && last > position {
			covered++
			fmt.Fprintf(output, "covered\t%s\t%s\tpassed later in the same log\n", event.Package, event.Test)
			continue
		}
		directory := strings.TrimPrefix(event.Package, "github.com/system-inc/adamic/")
		test := strings.Split(event.Test, "/")[0]
		var candidates []Row
		for _, row := range rows {
			if strings.TrimSuffix(row.File, "/"+base(row.File)) != directory {
				continue
			}
			for _, caller := range row.Callers {
				if caller == test {
					candidates = append(candidates, row)
					break
				}
			}
		}
		for _, row := range rows {
			if !ruleCovers(row, directory, event.Test, messages[k]) {
				continue
			}
			if !slices.ContainsFunc(candidates, func(other Row) bool { return other.File == row.File && other.ID == row.ID }) {
				candidates = append(candidates, row)
			}
		}
		if len(candidates) > 1 {
			var matched []Row
			for _, row := range candidates {
				literal, err := strconv.Unquote(row.Message)
				if err == nil && skipReasonMatches(literal, messages[k]) {
					matched = append(matched, row)
				}
			}
			candidates = matched
		}
		// A lone candidate is held to its reason too, so a by-name row can't take a different skip of the same test.
		// A pending row is held to its reason by checkPending and by main instead.
		if len(candidates) == 1 && candidates[0].Class != "pending" {
			if literal, ok := declaredReason(candidates[0]); ok && !skipReasonMatches(literal, messages[k]) {
				candidates = nil
			}
		}
		if found := awaitsInOutput.FindStringSubmatch(messages[k]); len(candidates) == 0 && found != nil {
			target := found[1]
			if strings.HasPrefix(target, "#") {
				if reviewLane(event.Package, test) {
					pending++
					fmt.Fprintf(output, "pending-task\t%s\t%s\tawaits %s\n", event.Package, event.Test, target)
					continue
				}
			} else if landed != nil {
				on, err := landed(target)
				switch {
				case err != nil:
					overdue++
					fmt.Fprintf(output, "pending-unknown\t%s\t%s\tskip message\tawaits %s: %v\n", event.Package, event.Test, target, err)
				case on:
					overdue++
					fmt.Fprintf(output, "pending-landed\t%s\t%s\tskip message\tawaits %s, which is on main, and the test still skips\n", event.Package, event.Test, target)
				default:
					pending++
					fmt.Fprintf(output, "pending\t%s\t%s\tskip message\tawaits %s\n", event.Package, event.Test, target)
				}
				continue
			}
		}
		if len(candidates) != 1 {
			unknown++
			fmt.Fprintf(output, "unknown\t%s\t%s\n", event.Package, event.Test)
			continue
		}
		row := candidates[0]
		if why := unmet(row, event.Package, platform, passed); why != "" {
			unknown++
			fmt.Fprintf(output, "unknown\t%s\t%s\n", event.Package, event.Test)
			fmt.Fprintf(output, "  %s reads unknown: %s\n", event.Test, why)
			continue
		}
		if row.Class == "pending" {
			if landed == nil || checkPending(row) != nil {
				unknown++
				fmt.Fprintf(output, "unknown\t%s\t%s\n", event.Package, event.Test)
				continue
			}
			on, err := landed(row.Awaits)
			if err != nil {
				overdue++
				fmt.Fprintf(output, "pending-unknown\t%s\t%s\t%s\tawaits %s: %v\n", event.Package, event.Test, row.ID, row.Awaits, err)
				continue
			}
			if on {
				overdue++
				fmt.Fprintf(output, "pending-landed\t%s\t%s\t%s\tawaits %s, which is on main, and the test still skips\n", event.Package, event.Test, row.ID, row.Awaits)
				continue
			}
			pending++
			fmt.Fprintf(output, "pending\t%s\t%s\t%s\tawaits %s\n", event.Package, event.Test, row.ID, row.Awaits)
			continue
		}
		switch row.Class {
		case "required-input", "measurement", "not-applicable", "opt-in-lane":
		default:
			unknown++
			fmt.Fprintf(output, "unknown\t%s\t%s\n", event.Package, event.Test)
			continue
		}
		fmt.Fprintf(output, "%s\t%s\t%s\t%s\t%s\n", row.Class, event.Package, event.Test, row.ID, row.Provides)
		if row.Class == "required-input" {
			required++
		}
	}
	fmt.Fprintf(output, "skips=%d required-input=%d unknown=%d pending=%d covered=%d\n", total, required, unknown, pending, covered)
	if required+unknown+overdue > 0 {
		return fmt.Errorf("gate skipped %d required-input tests; %d unclassified skips; %d pending skips past or unsure of their reason", required, unknown, overdue)
	}
	return nil
}

// ruleCovers says whether a rule row (Packages and Subtest) classes this skip: the skip is the row's subtest directly
// under a top-level test (never a deeper one), its package directory is one the row names, and its output says the
// row's message. A row with no subtest, no packages (nothing is under an empty list) or no readable message covers nothing, so a rule row fails closed.
func ruleCovers(row Row, directory, test, output string) bool {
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
	literal, err := strconv.Unquote(row.Message)
	return err == nil && literal != "" && templateMatches(literal, output)
}

// directoryUnder is a package directory held to a row's pattern: the directory itself, or with a trailing "/..." that
// directory and everything below it.
func directoryUnder(directory, pattern string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "/..."); ok {
		return prefix != "" && (directory == prefix || strings.HasPrefix(directory, prefix+"/"))
	}
	return pattern != "" && directory == pattern
}

// templateMatches holds a skip's output to a message literal with %s and %d directives (any other directive fails
// closed): each %s is one word and each %d a number, and the rest is the literal's own text.
func templateMatches(literal, output string) bool {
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
	matched, err := regexp.MatchString(pattern.String(), output)
	return err == nil && matched
}

func base(path string) string { parts := strings.Split(path, "/"); return parts[len(parts)-1] }

// unmet says why a conditional row doesn't hold for this skip, or "" when it does (or has no condition).
func unmet(row Row, pkg, platform string, passed map[string]bool) string {
	if !conditional(row) {
		return ""
	}
	if row.Class != "not-applicable" {
		return fmt.Sprintf("row %s carries a condition but is class %q, not not-applicable", row.ID, row.Class)
	}
	if len(row.Platforms) > 0 && !slices.Contains(row.Platforms, platform) {
		return fmt.Sprintf("not-applicable only on %s, and this log is from %s", strings.Join(row.Platforms, ", "), platform)
	}
	for _, sibling := range row.Siblings {
		if !passed[pkg+"/"+sibling] {
			return fmt.Sprintf("its sibling %s, which runs the work it leaves, has no pass in this log", sibling)
		}
	}
	return ""
}

// declaredReason is a row's skip reason when the census can hold a skip's output to it: a string literal whose
// only directives are %d, which skipReasonMatches understands. Other rows keep matching by name alone.
func declaredReason(row Row) (string, bool) {
	literal, err := strconv.Unquote(row.Message)
	if err != nil || literal == "" || strings.Count(literal, "%") != strings.Count(literal, "%d") {
		return "", false
	}
	return literal, true
}

// Skipf's numeric exit code changes the rendered message, not the declared site.
// Other unsupported format directives still fail closed when sites are ambiguous.
func skipReasonMatches(literal, output string) bool {
	if strings.Contains(output, literal) {
		return true
	}
	if !strings.Contains(literal, "%d") {
		return false
	}
	pattern := strings.ReplaceAll(regexp.QuoteMeta(literal), "%d", "[+-]?[0-9]+")
	matched, _ := regexp.MatchString(pattern, output)
	return matched
}
