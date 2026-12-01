package lower

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/system-inc/adamic/internal/ir"
)

// The wall 13 timing probe (#wavembw, never for main). With ADAMIC_W13=1, a first-link lowering prints a
// line starting "W13 " to stderr every 30 s, once more each time findCycles returns, and once as the
// lowering returns, naming where its time went: the label running now and each label's entries and
// seconds, ReachingAllocations' outermost calls and seconds by caller, projectionFrame's calls, seconds
// and the seconds of its fmt.Sprintf alone, the projection memos' hits and misses, and the frame keys
// stored. Without it every hook below returns at once. The lowering runs on one goroutine, so the depth
// counters are plain ints; what the ticker reads is atomic or behind w13Mutex.

// w13 is whether the probe is on, read once.
var w13 = os.Getenv("ADAMIC_W13") == "1"

var (
	w13Once  sync.Once
	w13Began time.Time

	// w13Mutex guards the labels: w13Label is the one running since w13LabelSince, and w13Labels each
	// label's entries and nanoseconds closed so far.
	w13Mutex      sync.Mutex
	w13Label      string
	w13LabelSince time.Time
	w13Labels     = map[string]*w13LabelTotals{}

	// w13FindCyclesRuns counts findCycles' runs.
	w13FindCyclesRuns atomic.Int64
)

type w13LabelTotals struct {
	entries     int64
	nanoseconds int64
}

// w13Begin starts the ticker, once, as a first-link lowering begins.
func w13Begin() {
	if !w13 {
		return
	}
	w13Once.Do(func() {
		w13Began = time.Now()
		w13Enter("lowering before the first firstLinkPass")
		go func() {
			for range time.Tick(30 * time.Second) {
				w13Print("tick", 20)
			}
		}()
	})
}

// w13Enter closes the running label's time and opens label.
func w13Enter(label string) {
	if !w13 {
		return
	}
	now := time.Now()
	w13Mutex.Lock()
	defer w13Mutex.Unlock()
	if w13Label != "" {
		w13Labels[w13Label].nanoseconds += int64(now.Sub(w13LabelSince))
	}
	totals := w13Labels[label]
	if totals == nil {
		totals = &w13LabelTotals{}
		w13Labels[label] = totals
	}
	totals.entries++
	w13Label, w13LabelSince = label, now
}

// w13Findings prints one "W13 FINDING" line for each stop a gathered run of findCycles met, numbered by the run,
// so which arm gives each run its new finding can be read off the log.
func w13Findings(gathered *firstLinkFindings) {
	if !w13 || gathered == nil {
		return
	}
	run := w13FindCyclesRuns.Load()
	for index, stop := range gathered.stops {
		text := strings.ReplaceAll(stop.Error(), "\n", " | ")
		if len(text) > 600 {
			text = text[:600]
		}
		fmt.Fprintf(os.Stderr, "W13 FINDING run=%d %d/%d %s\n", run, index+1, len(gathered.stops), text)
	}
}

// w13Walk counts the stops checkViewArrays' walk made in its run: placed by a function's body, by a statement of
// Main, or unplaced (stopWhere's ""), each member's distinct (where, member) pairs among the unplaced.
var w13Walk struct {
	function, statement, unplaced int
	unplacedMembers               map[string]int
}

// w13WalkStop counts one of the walk's stops.
func w13WalkStop(site stopSite, where, member string) {
	switch {
	case where == "":
		w13Walk.unplaced++
		if w13Walk.unplacedMembers == nil {
			w13Walk.unplacedMembers = map[string]int{}
		}
		kind := "function"
		if site.function < 0 {
			kind = "statement"
		}
		w13Walk.unplacedMembers[kind+" "+member]++
	case site.function >= 0:
		w13Walk.function++
	default:
		w13Walk.statement++
	}
}

// w13WalkEnd prints a W13 WALK line for the run and starts the next run's count.
func w13WalkEnd() {
	if !w13 {
		return
	}
	members := make([]string, 0, len(w13Walk.unplacedMembers))
	for member, count := range w13Walk.unplacedMembers {
		members = append(members, fmt.Sprintf("%s=%d", member, count))
	}
	sort.Strings(members)
	fmt.Fprintf(os.Stderr, "W13 WALK findCyclesRun=%d placedByFunction=%d placedByStatement=%d unplaced=%d unplacedByKindAndMember=[%s]\n", w13FindCyclesRuns.Load(), w13Walk.function, w13Walk.statement, w13Walk.unplaced, strings.Join(members, "; "))
	w13Walk.function, w13Walk.statement, w13Walk.unplaced, w13Walk.unplacedMembers = 0, 0, 0, nil
}

// w13Seconds is nanoseconds as seconds, to a tenth.
func w13Seconds(nanoseconds int64) string {
	return fmt.Sprintf("%.1fs", float64(nanoseconds)/1e9)
}

// w13Print prints one W13 line: kind, then the totals, then the labels by seconds, at most top of them
// (every one when top is 0).
func w13Print(kind string, top int) {
	if !w13 {
		return
	}
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	now := time.Now()
	type labelRow struct {
		name        string
		entries     int64
		nanoseconds int64
	}
	w13Mutex.Lock()
	running := w13Label
	rows := make([]labelRow, 0, len(w13Labels))
	for name, totals := range w13Labels {
		row := labelRow{name: name, entries: totals.entries, nanoseconds: totals.nanoseconds}
		if name == w13Label {
			row.nanoseconds += int64(now.Sub(w13LabelSince))
		}
		rows = append(rows, row)
	}
	w13Mutex.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].nanoseconds > rows[j].nanoseconds })
	if top > 0 && len(rows) > top {
		rows = rows[:top]
	}
	var line strings.Builder
	fmt.Fprintf(&line, "W13 %s t=%.0fs heapInuse=%.2fGiB gc=%d gcPause=%s gcCPU=%.3f", kind, now.Sub(w13Began).Seconds(), float64(memory.HeapInuse)/(1<<30), memory.NumGC, w13Seconds(int64(memory.PauseTotalNs)), memory.GCCPUFraction)
	fmt.Fprintf(&line, " running=%q findCyclesRuns=%d", running, w13FindCyclesRuns.Load())
	for caller, name := range w13ReachCallers {
		fmt.Fprintf(&line, " reach.%s=%d/%s", name, w13ReachCalls[caller].Load(), w13Seconds(w13ReachNanoseconds[caller].Load()))
	}
	fmt.Fprintf(&line, " reachInner=%d", w13ReachInner.Load())
	fmt.Fprintf(&line, " frame=%d/%s sprintf=%s sprintfBytes=%d", w13FrameCalls.Load(), w13Seconds(w13FrameNanoseconds.Load()), w13Seconds(w13FrameSprintfNanoseconds.Load()), w13FrameSprintfBytes.Load())
	fmt.Fprintf(&line, " frameMemo.hit=%d miss=%d openCut=%d", w13FrameHits.Load(), w13FrameMisses.Load(), w13FrameOpenCuts.Load())
	fmt.Fprintf(&line, " readMemo.hit=%d miss=%d busyCut=%d", w13ReadHits.Load(), w13ReadMisses.Load(), w13ReadBusyCuts.Load())
	fmt.Fprintf(&line, " frameKeysStored=%d bytes=%d frameMaps=%d", w13FrameKeys.Load(), w13FrameKeyBytes.Load(), w13FrameMaps.Load())
	fmt.Fprintf(&line, " valueKey=%d/%s", w13ValueKeyCalls.Load(), w13Seconds(w13ValueKeyNanoseconds.Load()))
	fmt.Fprintf(&line, " projectionIndex=%d/%s", w13IndexBuilds.Load(), w13Seconds(w13IndexNanoseconds.Load()))
	fmt.Fprintf(&line, " flowGraph=%d/%s viewArraysRounds=%d", w13FlowGraphs.Load(), w13Seconds(w13FlowGraphNanoseconds.Load()), w13ViewArraysRounds.Load())
	line.WriteString(" labels:")
	for _, row := range rows {
		fmt.Fprintf(&line, " [%s %d/%s]", row.name, row.entries, w13Seconds(row.nanoseconds))
	}
	line.WriteString("\n")
	os.Stderr.WriteString(line.String())
}

// w13FindCyclesRun is what one run of findCycles met, which w13RunEnd prints as the run returns: each gathered
// finding's arm, by its text, the label running when cycleFinder.stop took it; whether judgeCheckedViewReads ran;
// how many of checkViewArrays' recorded uses and casts lie in a unit trapped already, and how many of each stopped;
// and checkViewArrays' stops, every one it met where it keeps its first, those naming program.Source alone, and how
// many were distinct.
type w13FindCyclesRun struct {
	arms             map[string]string
	judged           bool
	uses             int
	usesTrapped      int
	casts            int
	castsTrapped     int
	useStops         int
	useStopsTrapped  int
	castStops        int
	castStopsTrapped int
	viewStops        int
	viewUnplaced     int
	stopTexts        map[string]bool
}

// w13Run is the run of findCycles under way, and w13Seen each finding's key by wall 12 A's rule (the pass, the
// site and the words) that an earlier run met.
var (
	w13Run  w13FindCyclesRun
	w13Seen = map[string]bool{}
)

// viewStop counts one of checkViewArrays' stops, text its site and member.
func (run *w13FindCyclesRun) viewStop(unplaced bool, text string) {
	if run.stopTexts == nil {
		run.stopTexts = map[string]bool{}
	}
	run.viewStops++
	if unplaced {
		run.viewUnplaced++
	}
	run.stopTexts[text] = true
}

// w13ArmNow is the arm of findCycles the running label names.
func w13ArmNow() string {
	w13Mutex.Lock()
	label := w13Label
	w13Mutex.Unlock()
	for _, arm := range []string{"viewPairGuard", "graphAdoptionBoundary", "judgeRecordSlots", "graphFlows", "checkViewArrays", "judgeCheckedViewReads", "graphTypes", "resolveCountTypes"} {
		if strings.HasSuffix(label, arm) {
			return arm
		}
	}
	return "other"
}

// noteArm notes the arm each stop of finding came from, the first time its text is met in the run.
func (run *w13FindCyclesRun) noteArm(finding error) {
	if run.arms == nil {
		run.arms = map[string]string{}
	}
	arm := w13ArmNow()
	stops := []error{finding}
	var nested *firstLinkFindings
	if errors.As(finding, &nested) {
		stops = nested.stops
	}
	for _, stop := range stops {
		if _, held := run.arms[stop.Error()]; !held {
			run.arms[stop.Error()] = arm
		}
	}
}

// w13Words is a stop's kind and words, as firstLinkRow makes a row's, or its text for any other error.
func w13Words(stop error) (string, string) {
	var notYet *NotYet
	var refused *Refused
	switch {
	case errors.As(stop, &notYet):
		return "NotYet", notYet.What
	case errors.As(stop, &refused):
		return "Refused", refused.What
	}
	return "Error", stop.Error()
}

// w13Short is text on one line, at most limit bytes.
func w13Short(text string, limit int) string {
	text = strings.ReplaceAll(text, "\n", " | ")
	if len(text) > limit {
		text = text[:limit]
	}
	return text
}

// w13Base is a site from its file's base name on.
func w13Base(site string) string {
	return site[strings.LastIndex(site, "/")+1:]
}

// w13RunEnd prints, as a run of findCycles returns err, one W13 RUN line for the run and one W13 FINDING line for
// each of its findings, before firstLinkPass takes them.
func (l *lowering) w13RunEnd(err error) {
	run := w13FindCyclesRuns.Load()
	var stops []error
	direct := false
	var gathered *firstLinkFindings
	if errors.As(err, &gathered) {
		stops = gathered.stops
	} else if err != nil {
		stops, direct = []error{err}, true
	}
	fmt.Fprintf(os.Stderr, "W13 RUN run=%d findings=%d direct=%t judgeCheckedViewReadsRan=%t viewArrayUses=%d usesInTrappedUnits=%d useStops=%d useStopsInTrappedUnits=%d viewArrayCasts=%d castsInTrappedUnits=%d castStops=%d castStopsInTrappedUnits=%d checkViewArraysStops=%d unplaced=%d distinct=%d\n",
		run, len(stops), direct, w13Run.judged, w13Run.uses, w13Run.usesTrapped, w13Run.useStops, w13Run.useStopsTrapped, w13Run.casts, w13Run.castsTrapped, w13Run.castStops, w13Run.castStopsTrapped, w13Run.viewStops, w13Run.viewUnplaced, len(w13Run.stopTexts))
	keys := []string{}
	slotKeys := []string{}
	for _, stop := range stops {
		arm := w13Run.arms[stop.Error()]
		if arm == "" {
			arm = w13ArmNow()
			if direct {
				arm += "(returned)"
			}
		}
		site := firstLinkStopSite(stop)
		kind, what := w13Words(stop)
		key := "findCycles\x00" + site + "\x00" + kind + ": " + what
		repeat := "no"
		if w13Seen[key] {
			repeat = "yes"
		}
		keys = append(keys, key)
		trapped := "unplaceable"
		if unit := l.firstLinkPassUnit(site); site != "" && unit != nil {
			trapped = "no"
			if l.firstLinkSkips(unit) {
				trapped = "yes"
			}
		}
		unitName := "-"
		if unit := l.firstLinkPassUnit(site); site != "" && unit != nil {
			unitName = l.firstLinkUnitName(unit)
			unitName = unitName[strings.LastIndex(unitName, "/")+1:]
		}
		slot, slotSeen := w13RecordSlots[stop.Error()], "-"
		if slot != "" {
			slotSeen = "no"
			if w13SlotsSeen[slot] {
				slotSeen = "yes"
			}
			slotKeys = append(slotKeys, slot)
		}
		fmt.Fprintf(os.Stderr, "W13 FINDING run=%d arm=%s sub=%s site=%s unit=%q slot=%q slotSeenBefore=%s repeat=%s trappedUnit=%s words=%s\n", run, arm, w13Sub(arm, what), w13Base(site), unitName, slot, slotSeen, repeat, trapped, w13Short(kind+": "+what, 200))
	}
	for _, key := range keys {
		w13Seen[key] = true
	}
	for _, slot := range slotKeys {
		w13SlotsSeen[slot] = true
	}
}

// w13RecordSlots is each record-slot stop's slot, by its text: the write's kind, field and holder, or the cell; and
// w13SlotsSeen each slot an earlier run's finding named.
var (
	w13RecordSlots = map[string]string{}
	w13SlotsSeen   = map[string]bool{}
)

// w13Sub is the graphTypes sub-judgment a finding of arm with words what came from, the boundary's by its words.
func w13Sub(arm, what string) string {
	if arm != "graphAdoptionBoundary" {
		return arm
	}
	for _, sub := range []struct{ words, name string }{
		{"a dynamic-shape object", "dynamicShape"},
		{"whose provenance the host binding holds", "hostView"},
		{"whose result lowering makes outside", "unplanned"},
		{"[key, value] pair", "unplannedPair"},
		{"a NodeArray on a cycle", "nodeArray"},
		{"decodeJson<", "decode"},
	} {
		if strings.Contains(what, sub.words) {
			return sub.name
		}
	}
	return "boundaryOther"
}

// w13Taken prints how firstLinkPass took one of findCycles' findings: trapped its unit, passed it over as a repeat,
// a Gap, an Echo, and so on.
func w13Taken(name, outcome string, row ir.Trap) {
	if !w13 || name != "findCycles" {
		return
	}
	fmt.Fprintf(os.Stderr, "W13 TAKEN run=%d outcome=%s unit=%q site=%s words=%s\n", w13FindCyclesRuns.Load(), outcome, row.Unit, w13Base(row.Site), w13Short(row.Kind+": "+row.Reason, 160))
}

// w13RangeStop prints one W13 RANGE line for a stop of checkRangeUnionReads: the function whose body holds it, or
// Main's statement, whether that function is a helper, the unit that made it and whether that unit is trapped, and
// every use of it firstLinkHelperUses finds, each with whether its unit is trapped.
func (l *lowering) w13RangeStop(site stopSite, stop error, uses map[int][]firstLinkHelperUse) {
	short := func(name string) string { return name[strings.LastIndex(name, "/")+1:] }
	name, helper, maker, makerTrapped := "-", false, "-", "-"
	if site.function >= 0 {
		name = l.result.Functions[site.function].Name
		helper = l.functionNodes[site.function] == nil
		if unit := l.firstLinkHelperUnits[site.function]; unit != nil {
			_, trapped := l.firstLinkTrappedAt(unit)
			maker, makerTrapped = short(l.firstLinkUnitName(unit)), fmt.Sprint(trapped)
		}
	}
	owners := []string{}
	live := 0
	for _, use := range uses[site.function] {
		switch {
		case site.function < 0:
		case use.function >= 0 && l.functionNodes[use.function] != nil:
			_, trapped := l.firstLinkTrappedAt(l.functionNodes[use.function])
			if !trapped {
				live++
			}
			owners = append(owners, fmt.Sprintf("%s(trapped=%t)", short(l.firstLinkUnitName(l.functionNodes[use.function])), trapped))
		case use.function >= 0:
			owners = append(owners, fmt.Sprintf("helper:%s#%d", l.result.Functions[use.function].Name, use.function))
		case use.statement != nil:
			_, trapped := l.firstLinkTrappedAt(use.statement)
			if !trapped {
				live++
			}
			owners = append(owners, fmt.Sprintf("%s(trapped=%t)", short(l.firstLinkUnitName(use.statement)), trapped))
		default:
			owners = append(owners, "table:"+use.table)
		}
	}
	count := len(owners)
	if len(owners) > 30 {
		owners = owners[:30]
	}
	fmt.Fprintf(os.Stderr, "W13 RANGE site=%s function=%d statement=%d name=%s helper=%t maker=%q makerTrapped=%s uses=%d liveUnitUses=%d owners=[%s] words=%s\n",
		w13Base(firstLinkStopSite(stop)), site.function, site.statement, name, helper, maker, makerTrapped, count, live, strings.Join(owners, "; "), w13Short(stop.Error(), 160))
}
