package whole_suite

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// Once go test has ended, passed or failed, the step holds each package's own reads to its unit key, by the test log
// its test binary wrote (test_logs.go) and the audit that holds a traced fill's reads (audit_reads), and says on its
// output what each read outside its key: a file or a lookup each by name, the directories it listed that its key holds
// as no set by their topmost. A key that leaves out a read lets a pass be reused after what was read has changed. It
// reports and changes no verdict, and an audit that can't be made says why.

// testLogHears is what a test log leaves out, said after every audit, so a package with no finding isn't taken for one
// whose key is known to hold everything its tests depend on.
const testLogHears = "go's test log hears only what each test process asked of package os while its tests ran: no " +
	"child process's read, no raw system call's, and none made before the tests started, so none here says a key is " +
	"whole"

// namesRoom is how many characters of names one line holds, so a line and the words around its names stay under what a
// step's output keeps of a line (report.TextBound) and no name is cut away unsaid.
const namesRoom = 220

// keysOfTree are the keys of the tree open opens, as the audit takes them.
func keysOfTree(open func() (*unit_key.Keyer, error)) (audit_reads.Keys, error) {
	keyer, openError := open()
	if openError != nil {
		return nil, openError
	}
	return audit_reads.KeysOf(keyer)
}

// sayTestReads says what each package that ran read outside its key, by the logs taken and by the keys keysOf answers,
// which is asked only once a package has run.
func sayTestReads(
	stepContext *steward.Context,
	taken *takenLogs,
	events *suiteEvents,
	keysOf func() (audit_reads.Keys, error),
) {
	ended := events.endedPackages()
	if len(ended) == 0 {
		return
	}
	began := time.Now()
	var said []string
	auditError := taken.failed
	if auditError == nil {
		said, auditError = testReadsOf(taken.logs, ended, keysOf)
	}
	if auditError != nil {
		said = []string{fmt.Sprintf("not audited, so nothing is said of any package's reads: %v", auditError)}
	} else {
		said = append(said, fmt.Sprintf("%d bytes of test logs, each read as its package ended, in %s, and held to "+
			"their keys in %s", taken.logs.Bytes(), taken.took.Round(time.Millisecond),
			time.Since(began).Round(time.Millisecond)), testLogHears)
	}
	for _, line := range said {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: reads: %s\n", TestsName, line)
	}
}

// testReadsOf are the lines said of the packages ended names, each by whether it passed, whose logs are logs.
func testReadsOf(
	logs *audit_reads.TestLogs,
	ended map[string]bool,
	keysOf func() (audit_reads.Keys, error),
) ([]string, error) {
	keys, keysError := keysOf()
	if keysError != nil {
		return nil, fmt.Errorf("the tree can't be keyed: %w", keysError)
	}
	ran := map[string]string{}
	for directory, importPath := range keys.Units() {
		if _, isEnded := ended[importPath]; isEnded {
			ran[directory] = importPath
		}
	}
	report, auditError := audit_reads.Audit(logs.Trace(), audit_reads.KeysOfRan(keys, ran))
	if auditError != nil {
		return nil, auditError
	}
	return readsSaid(report, ran, ended, logs.Cut()), nil
}

// readsSaid are report's lines over the packages that ran, ran by directory to import path, ended each by whether it
// passed and cut those whose log was cut short, each package named by its directory: the counts first, which sum up
// all the rest; each file and lookup outside a package's key, every one by name; the directories it listed that its
// key holds as no set, by their topmost; each doubt, a package that failed and one whose log was cut among them, since
// either log may hold less than a pass reads; and the packages with none. Only a package that passed, whose run was
// judged by a whole log and that has no finding, is said to have none, a file its key holds in its modules part alone
// being no gap and counted apart.
func readsSaid(report audit_reads.Report, ran map[string]string, ended map[string]bool, cut []string) []string {
	files := map[string][]string{}
	listed := map[string][]string{}
	counts := map[audit_reads.FindingKind]int{}
	for _, finding := range report.Findings {
		counts[finding.Kind]++
		switch finding.Kind {
		case audit_reads.FindingModules:
		case audit_reads.FindingListing:
			listed[finding.Unit] = append(listed[finding.Unit], finding.File)
		default:
			files[finding.Unit] = append(files[finding.Unit], finding.File+": "+finding.Why)
		}
	}
	lines := []string{}
	none := []string{}
	doubts := slices.Clone(report.Doubts)
	for _, directory := range slices.Sorted(maps.Keys(ran)) {
		unit := ran[directory]
		for _, file := range files[unit] {
			lines = append(lines, directory+" read "+file)
		}
		if topmost := topmostOf(listed[unit]); len(topmost) > 0 {
			first := namesLines(topmost)[0]
			more := ""
			if left := len(topmost) - len(strings.Split(first, ", ")); left > 0 {
				more = fmt.Sprintf(" and %d more", left)
			}
			lines = append(lines, fmt.Sprintf("%s listed %d directories its key holds as no set, so an entry added to "+
				"one may not move the key, at or under %s%s", directory, len(listed[unit]), first, more))
		}
		isCut := slices.Contains(cut, unit)
		switch {
		case isCut:
			doubts = append(doubts, directory+"'s test log was cut short, so it may hold less than its tests read")
		case !ended[unit]:
			doubts = append(doubts, directory+" failed, so its tests may have read less than a pass reads")
		case len(files[unit])+len(listed[unit]) == 0 && slices.Contains(report.Units, unit):
			none = append(none, directory)
		}
	}
	for _, doubt := range doubts {
		lines = append(lines, "doubt: "+doubt)
	}
	for _, names := range namesLines(none) {
		lines = append(lines, "none outside the key of "+names)
	}
	said := fmt.Sprintf("%d of the %d packages that ran are judged, %d with none: %d files and %d "+
		"lookups outside their keys, %d directories listed that their keys hold as no set, %d module files a modules "+
		"part alone holds, %d reads held, %d doubts", len(report.Units), len(ended), len(none),
		counts[audit_reads.FindingFile], counts[audit_reads.FindingLookup], counts[audit_reads.FindingListing],
		counts[audit_reads.FindingModules], report.Held, len(doubts))
	return slices.Concat([]string{said}, lines)
}

// namesLines are names joined by commas, as many to a line as namesRoom holds, and one at least.
func namesLines(names []string) []string {
	lines := []string{}
	for _, name := range names {
		if last := len(lines) - 1; last >= 0 && len(lines[last])+len(", ")+len(name) <= namesRoom {
			lines[last] += ", " + name
			continue
		}
		lines = append(lines, name)
	}
	return lines
}

// topmostOf are the directories of directories, paths from the tree's root, that lie under no other of them, sorted.
func topmostOf(directories []string) []string {
	topmost := []string{}
	for _, directory := range slices.Sorted(slices.Values(directories)) {
		under := false
		for above := directory; above != "." && !under; {
			above = path.Dir(above)
			under = slices.Contains(directories, above)
		}
		if !under {
			topmost = append(topmost, directory)
		}
	}
	return topmost
}
