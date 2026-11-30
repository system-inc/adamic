package lower

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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
	unplacedMembers                map[string]int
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
