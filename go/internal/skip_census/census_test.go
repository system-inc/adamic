package skip_census

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// probePackage is the import path of the package every log here skips in, whose directory is probe.
const probePackage = modulePrefix + "probe"

// judged is what the census said of one log: its summary, its verdicts, and whether any of them fails the run.
type judged struct {
	summary  string
	verdicts []Verdict
	failed   bool
}

// judge reads log, go test -json's events a line each, and classes its skips by rows on platform, asking landed.
func judge(test *testing.T, log string, rows []Row, landed Landed, platform string) judged {
	test.Helper()
	census := &Census{}
	for line := range strings.Lines(log) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event Event
		if decodeError := json.Unmarshal([]byte(line), &event); decodeError != nil {
			test.Fatalf("the log's line %q isn't an event: %v", line, decodeError)
		}
		census.Read(event)
	}
	verdicts := census.Verdicts(rows, landed, platform)
	return judged{
		summary:  Summary(verdicts),
		verdicts: verdicts,
		failed:   slices.ContainsFunc(verdicts, func(verdict Verdict) bool { return verdict.Fails }),
	}
}

// classesOf is the class of each verdict said, in the log's order.
func classesOf(said judged) []string {
	var classes []string
	for _, verdict := range said.verdicts {
		classes = append(classes, verdict.Class)
	}
	return classes
}

// skipEvents is one skip's reason and its skip event, as go test -json writes them.
func skipEvents(importPath string, test string, reason string) string {
	return fmt.Sprintf("{\"Action\":\"output\",\"Package\":%q,\"Test\":%q,\"Output\":%q}\n"+
		"{\"Action\":\"skip\",\"Package\":%q,\"Test\":%q}\n", importPath, test, "    probe_test.go:9: "+reason+"\n",
		importPath, test)
}

// verdictEvent is a test's end, as go test -json writes it.
func verdictEvent(action string, importPath string, test string) string {
	return fmt.Sprintf("{\"Action\":%q,\"Package\":%q,\"Test\":%q}\n", action, importPath, test)
}

// A skip its row classes required-input fails the run, naming what it lacks; measurement, not-applicable and
// opt-in-lane pass; a skip no row classes fails as unknown; a package's own skip, its [no test files], is no test's.
// Mutants: required-input read as passing; a skip with no row read as passing.
func TestSkipCensusClassesASkipByItsRow(test *testing.T) {
	test.Parallel()
	rows := []Row{{File: "probe/probe_test.go", ID: "TestProbe:hash", Class: ClassRequiredInput,
		Callers: []string{"TestProbe"}, Provides: "ADAMIC_TYPESCRIPT_SOURCE: the pinned checkout"}}
	log := verdictEvent("skip", probePackage, "TestProbe/subtest")
	required := judge(test, log, rows, nil, "linux")
	if !required.failed || required.summary != "skips=1 required-input=1 unknown=0 pending=0 covered=0" ||
		!strings.Contains(required.verdicts[0].Says, "ADAMIC_TYPESCRIPT_SOURCE") {
		test.Errorf("a required input missing read %s %+v, want it failing and naming the input", required.summary,
			required.verdicts)
	}
	for _, class := range []string{ClassMeasurement, ClassNotApplicable, ClassOptInLane} {
		rows[0].Class = class
		said := judge(test, log, rows, nil, "linux")
		if said.failed || !slices.Equal(classesOf(said), []string{class}) {
			test.Errorf("a %s skip read %s %v, want it passing", class, said.summary, classesOf(said))
		}
	}
	if said := judge(test, log, nil, nil, "linux"); !said.failed || said.summary != "skips=1 required-input=0 "+
		"unknown=1 pending=0 covered=0" {
		test.Errorf("a skip with no row read %s, want it unknown", said.summary)
	}
	if said := judge(test, verdictEvent("skip", "empty", ""), nil, nil, "linux"); said.failed ||
		said.summary != "skips=0 required-input=0 unknown=0 pending=0 covered=0" {
		test.Errorf("a package with no test files read %s, want no skip", said.summary)
	}
}

// Of two rows for one test, the skip's message picks its own, and a skip that says neither is unknown. A lone row is
// held to its reason too, with a %d read as a number, so a row naming a test can't take a different skip of it; a row
// whose reason the census can't read matches by name. Mutants: the message left unread among several rows; a lone
// row matched by name alone, and another reason passes.
func TestSkipCensusHoldsASkipToItsRowsReason(test *testing.T) {
	test.Parallel()
	rows := []Row{
		{File: "probe/probe_test.go", ID: "first", Class: ClassRequiredInput, Callers: []string{"TestProbe"},
			Message: `"corpus missing"`, Provides: "the corpus"},
		{File: "probe/probe_test.go", ID: "second", Class: ClassMeasurement, Callers: []string{"TestProbe"},
			Message: `"opt in"`, Provides: "the measurement lane"},
	}
	if said := judge(test, skipEvents(probePackage, "TestProbe", "opt in"), rows, nil, "linux"); said.failed ||
		!slices.Equal(classesOf(said), []string{ClassMeasurement}) {
		test.Errorf("the skip saying opt in read %v, want measurement", classesOf(said))
	}
	if said := judge(test, verdictEvent("skip", probePackage, "TestProbe"), rows, nil, "linux"); !said.failed {
		test.Errorf("a skip saying neither row's reason read %v, want unknown", classesOf(said))
	}

	row := Row{File: "probe/probe_test.go", ID: "manifest", Class: ClassOptInLane, Callers: []string{"TestVolume_003"},
		Message: `"ADAMIC_VOLUME_REPOSITORY_MANIFEST is not configured"`, Provides: "the heavy-unit lane"}
	check := func(row Row, reason string) judged {
		return judge(test, skipEvents(probePackage, "TestVolume_003", reason), []Row{row}, nil, "linux")
	}
	if said := check(row, "ADAMIC_VOLUME_REPOSITORY_MANIFEST is not configured"); said.failed {
		test.Errorf("a lone row's own reason read %v, want opt-in-lane", classesOf(said))
	}
	if said := check(row, "ADAMIC_TYPESCRIPT_SOURCE is not configured"); !said.failed {
		test.Errorf("another reason under a lone row's name read %v, want unknown", classesOf(said))
	}
	numeric := row
	numeric.Message = `"Node exit %d"`
	if said := check(numeric, "Node exit 70"); said.failed {
		test.Errorf("a numeric reason read %v, want it classed", classesOf(said))
	}
	if said := check(numeric, "Node exit missing"); !said.failed {
		test.Errorf("a non-numeric exit read %v, want unknown", classesOf(said))
	}
	for _, message := range []string{"why", "", `"missing %s"`} {
		unread := row
		unread.Message = message
		if said := check(unread, "anything at all"); said.failed {
			test.Errorf("a row with the unreadable reason %q read %v, want it matched by name", message,
				classesOf(said))
		}
	}
}

// A skip followed by a pass of the same test in the same run is covered; a pass followed by a skip, or a skip alone,
// is classed as ever. Mutant: any pass of the test covers its skip, and the pass before the skip passes.
func TestSkipCensusCountsASkipALaterPassCovers(test *testing.T) {
	test.Parallel()
	skip := verdictEvent("skip", modulePrefix+"go/compiler/native", "TestWASIUnit03")
	pass := verdictEvent("pass", modulePrefix+"go/compiler/native", "TestWASIUnit03")
	for _, each := range []struct {
		log     string
		summary string
		failed  bool
	}{
		{skip + pass, "skips=1 required-input=0 unknown=0 pending=0 covered=1", false},
		{pass + skip, "skips=1 required-input=0 unknown=1 pending=0 covered=0", true},
		{skip, "skips=1 required-input=0 unknown=1 pending=0 covered=0", true},
	} {
		said := judge(test, each.log, nil, nil, "linux")
		if said.failed != each.failed || said.summary != each.summary {
			test.Errorf("the log %q read %s (failed %t), want %s", each.log, said.summary, said.failed, each.summary)
		}
	}
}

// A row with siblings holds only while every sibling passes in the same run, wherever its pass is; a row with
// platforms holds only on a run on one of them; and a condition holds only on a not-applicable row. Mutants: a sibling
// read by any end, and a skipped sibling passes; the platform left unread, and darwin passes.
func TestSkipCensusHoldsAConditionalRowToItsCondition(test *testing.T) {
	test.Parallel()
	rows := []Row{{File: "probe/probe_test.go", ID: "bench", Class: ClassNotApplicable,
		Callers: []string{"TestProbe_002"}, Message: `"set BENCH=1"`, Siblings: []string{"TestProbe_001"},
		Provides: "round 1 runs the work"}}
	skip := skipEvents(probePackage, "TestProbe_002", "set BENCH=1")
	if said := judge(test, skip+verdictEvent("pass", probePackage, "TestProbe_001"), rows, nil, "linux"); said.failed {
		test.Errorf("a sibling passing after the skip read %v, want not-applicable", said.verdicts)
	}
	for name, log := range map[string]string{
		"absent":         skip,
		"skipped":        skip + verdictEvent("skip", probePackage, "TestProbe_001"),
		"failed":         skip + verdictEvent("fail", probePackage, "TestProbe_001"),
		"only a subtest": skip + verdictEvent("pass", probePackage, "TestProbe_001/inner"),
		"other package":  skip + verdictEvent("pass", modulePrefix+"other", "TestProbe_001"),
	} {
		said := judge(test, log, rows, nil, "linux")
		if !said.failed || !strings.Contains(said.verdicts[0].Says, "TestProbe_001") {
			test.Errorf("a sibling %s read %+v, want the shard unknown naming its sibling", name, said.verdicts)
		}
	}
	measured := slices.Clone(rows)
	measured[0].Class = ClassMeasurement
	passed := skip + verdictEvent("pass", probePackage, "TestProbe_001")
	if said := judge(test, passed, measured, nil, "linux"); !said.failed {
		test.Errorf("a condition on a measurement row read %v, want unknown", said.verdicts)
	}

	darwin := []Row{{File: "probe/probe_test.go", ID: "darwin", Class: ClassNotApplicable,
		Callers: []string{"TestProduct_DarwinLeaks"}, Message: `"Darwin-only product"`, Platforms: []string{"linux"},
		Provides: "runs on the Mac leg"}}
	log := skipEvents(probePackage, "TestProduct_DarwinLeaks", "Darwin-only product")
	for _, platform := range []string{"linux", "darwin", "windows"} {
		if said := judge(test, log, darwin, nil, platform); said.failed != (platform != "linux") {
			test.Errorf("a Linux-only row on %s read %v", platform, said.verdicts)
		}
	}
}

// A rule row classes a skip of <any test>/<Subtest> under the packages it names, whatever the test's name, when the
// skip says the row's message, as every steward test that runs a tool skips its RealTools subtest unless a variable
// is set. Mutants, each read red by a case below: the packages not held; the subtest not held; the message not held;
// a deeper subtest taken for the row's own.
func TestSkipCensusClassesASubtestSkipByARuleRow(test *testing.T) {
	test.Parallel()
	row := Row{File: "go/command/steward/gate/gate_fixture/tool_runs.go", ID: "EachRunner:RealTools",
		Callers: []string{"EachRunner"}, Message: `"runs the machine's real tools: run it with %s=1 go test ` +
			`./go/command/steward/..."`, Class: ClassOptInLane, Provides: "the steward's real-tools lane",
		Packages: []string{"go/command/steward/...", "go/command/adamic_stock_js"}, Subtest: "RealTools"}
	reason := "runs the machine's real tools: run it with ADAMIC_STEWARD_REAL_TOOLS=1 go test ./go/command/steward/..."
	for _, each := range []struct {
		name    string
		path    string
		test    string
		reason  string
		changed func(Row) Row
		classed bool
	}{
		{"a test under the rule", "go/command/steward/go_checks", "TestAnyPort/RealTools", reason, nil, true},
		{"the rule's own directory", "go/command/steward", "TestAnything/RealTools", reason, nil, true},
		{"a package named exactly", "go/command/adamic_stock_js", "TestStock/RealTools", reason, nil, true},
		{"below an exact package", "go/command/adamic_stock_js/inner", "TestAnything/RealTools", reason, nil, false},
		{"a directory only starting alike", "go/command/stewardship", "TestAnything/RealTools", reason, nil, false},
		{"a top-level skip", "go/command/steward/go_checks", "TestAnything", reason, nil, false},
		{"another subtest", "go/command/steward/go_checks", "TestAnything/RecordedTools", reason, nil, false},
		{"a deeper subtest", "go/command/steward/go_checks", "TestAnything/RealTools/inner", reason, nil, false},
		{"another reason", "go/command/steward/go_checks", "TestAnything/RealTools", "no go here", nil, false},
		{"no packages", "go/command/steward/go_checks", "TestAnything/RealTools", reason,
			func(row Row) Row { row.Packages = nil; return row }, false},
		{"no subtest", "go/command/steward/go_checks", "TestAnything/RealTools", reason,
			func(row Row) Row { row.Subtest = ""; return row }, false},
		{"a directive the census can't read", "go/command/steward/go_checks", "TestAnything/RealTools", reason,
			func(row Row) Row { row.Message = `"run it with %v"`; return row }, false},
	} {
		use := row
		if each.changed != nil {
			use = each.changed(row)
		}
		said := judge(test, skipEvents(modulePrefix+each.path, each.test, each.reason), []Row{use}, nil, "linux")
		if said.failed == each.classed {
			test.Errorf("%s read %+v, want classed %t", each.name, said.verdicts, each.classed)
		}
	}
}

// A pending skip passes while its branch is off main and fails once it lands with the test still skipping, when the
// branch can't be asked about, or when nothing can ask. A skip with no row whose message says it awaits a task passes
// only in the review lane. Mutants: a landed branch read as pending; a task-pending skip taken from any test.
func TestSkipCensusHoldsAPendingSkipToItsBranch(test *testing.T) {
	test.Parallel()
	row := Row{File: "probe/probe_test.go", ID: "TestProbe:pending", Class: ClassPending,
		Callers: []string{"TestProbe"},
		Message: `"awaits codex/feature: the bridge returns its error"`, Awaits: "codex/feature",
		Provides: "waits on codex/feature"}
	log := verdictEvent("skip", probePackage, "TestProbe")
	off := func(string) (bool, error) { return false, nil }
	on := func(string) (bool, error) { return true, nil }
	gone := func(string) (bool, error) { return false, fmt.Errorf("origin has no branch codex/feature") }
	for _, each := range []struct {
		name   string
		landed Landed
		class  string
	}{
		{"off main", off, ClassPending},
		{"on main", on, VerdictPendingLanded},
		{"unanswerable", gone, VerdictPendingUnknown},
		{"nobody to ask", nil, VerdictUnknown},
	} {
		said := judge(test, log, []Row{row}, each.landed, "linux")
		if !slices.Equal(classesOf(said), []string{each.class}) || said.failed != (each.class != ClassPending) {
			test.Errorf("a pending skip %s read %v, want %s", each.name, classesOf(said), each.class)
		}
	}
	unnamed := Row{Awaits: "codex/feature", Message: `"needs codex/feature"`}
	if pendingError := checkPending(unnamed); pendingError == nil {
		test.Error("a pending message naming no awaited branch passed")
	}

	oracle := reviewLanePackage
	task := skipEvents(oracle, "TestReviewProgramsAgreeWithNode/r1.a", "awaits #cxr5x2v: catchable RangeError")
	if said := judge(test, task, nil, off, "linux"); said.failed ||
		!slices.Equal(classesOf(said), []string{VerdictPendingTask}) {
		test.Errorf("a review program awaiting a task read %v, want pending-task", classesOf(said))
	}
	for _, other := range []string{
		skipEvents(oracle+"_extra", "TestReviewProgramsAgreeWithNode/r3.a", "awaits #cxr5x2v: catchable RangeError"),
		skipEvents(oracle, "TestSomethingElse", "awaits #cxr5x2v: anything"),
		skipEvents(probePackage, "TestProbe", "not ready"),
	} {
		if said := judge(test, other, nil, off, "linux"); !said.failed {
			test.Errorf("%q read %v, want unknown", other, classesOf(said))
		}
	}
	branch := skipEvents(oracle, "TestReviewProgramsAgreeWithNode/p06.a", "awaits compiler/fix: the second parameter")
	if said := judge(test, branch, nil, on, "linux"); !slices.Equal(classesOf(said), []string{VerdictPendingLanded}) {
		test.Errorf("a skip awaiting a landed branch read %v, want pending-landed", classesOf(said))
	}
}

// Load takes a list of rows it can hold, and refuses a row naming a file and ID twice, an unknown class, no
// provision, a skip after an opt-in switch that isn't required-input (a refused fixture's aside), a condition on a row
// that isn't not-applicable, an unknown field and anything after the list. Mutant: Load reads without checking the
// rows, and each of them loads.
func TestSkipCensusLoadsOnlyRowsItCanHold(test *testing.T) {
	test.Parallel()
	encoded := func(rows ...Row) []byte {
		content, encodeError := json.Marshal(rows)
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		return content
	}
	row := Row{File: "probe_test.go", ID: "TestProbe:hash", Class: ClassRequiredInput, Provides: "fixture"}
	if _, loadError := Load(encoded(row)); loadError != nil {
		test.Fatalf("a good row didn't load: %v", loadError)
	}
	refused := Row{File: "wasi_test.go", ID: "TestWASIEmission:hash", Condition: "!fixture.lowers",
		Class: ClassNotApplicable, Provides: "refused by lowering", OptInOn: []string{"ADAMIC_ORACLE_WASI"}}
	conditioned := Row{File: "probe_test.go", ID: "c", Class: ClassNotApplicable, Provides: "round 1",
		Siblings: []string{"TestProbe_001"}, Platforms: []string{"linux"}}
	if _, loadError := Load(encoded(refused, conditioned)); loadError != nil {
		test.Fatalf("a refused fixture in an opt-in lane, or a conditional not-applicable row, didn't load: %v",
			loadError)
	}
	optedIn := refused
	optedIn.Condition = "sysroot == \"\""
	conditionedLane := conditioned
	conditionedLane.Class = ClassOptInLane
	unknownClass := row
	unknownClass.Class = "optional"
	unprovided := row
	unprovided.Provides = ""
	for name, content := range map[string][]byte{
		"duplicate":                   encoded(row, row),
		"an unknown class":            encoded(unknownClass),
		"no provision":                encoded(unprovided),
		"an opt-in skip not required": encoded(optedIn),
		"a conditional opt-in-lane":   encoded(conditionedLane),
		"an unknown field":            []byte(`[{"file": "a_test.go", "class": "measurement", "why": "x"}]`),
		"a trailing value":            append(encoded(row), []byte("[]")...),
		"null":                        []byte("null"),
	} {
		if _, loadError := Load(content); loadError == nil {
			test.Errorf("%s loaded", name)
		}
	}
}
