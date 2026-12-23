package audit_reads

import (
	"slices"
	"testing"
)

// Every read the audit counts as the kernel's or the system's has its path in the report, and no other read has.
func TestAReportHoldsThePathOfEachReadItCountsOfTheMachine(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, fillLines(test)), fillKeys())
	counted := map[Place]int{}
	for _, read := range report.Machine {
		counted[read.Place]++
		if len(read.Ways) == 0 {
			test.Errorf("%s has no way it was reached", read.Path)
		}
	}
	for _, place := range []Place{PlaceKernel, PlaceSystem} {
		if counted[place] == 0 || counted[place] != report.Apart[place] {
			test.Errorf("%d paths of the %s are held and %d are counted", counted[place], place, report.Apart[place])
		}
	}
	if len(counted) != 2 {
		test.Errorf("the places held are %v, want the kernel's and the system's alone", counted)
	}
	if !slices.ContainsFunc(report.Machine, func(read MachineRead) bool {
		return read.Unit == fillModule+"/lib" && read.Path == "/proc/self/maps" && slices.Equal(read.Ways, []string{"content"})
	}) {
		test.Errorf("lib's read of /proc/self/maps isn't among %v", report.Machine)
	}
}

// A /proc path's numbers are folded, and a number in a name, or in a path elsewhere, is kept.
func TestAProcPathIsFoldedByItsNumbersAlone(test *testing.T) {
	test.Parallel()
	for name, want := range map[string]string{
		"/proc/412/task/413/fd/7": "/proc/<n>/task/<n>/fd/<n>",
		"/proc/self/maps":         "/proc/self/maps",
		"/proc/sys/net/ipv4/x":    "/proc/sys/net/ipv4/x",
		"/usr/lib/12/x":           "/usr/lib/12/x",
	} {
		if got := FoldedPath(name); got != want {
			test.Errorf("%s is folded to %s, want %s", name, got, want)
		}
	}
}
