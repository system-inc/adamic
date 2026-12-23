package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// A program one of whose commands timed out beside the rest of the run is set aside, and once every worker is done it
// runs again by itself under long limits, so a slow program that agrees with Node passes (#8hmv3q9). All such runs
// together are bounded, so one bug that hangs fifty programs can't hold a merge for hours: what the bound leaves
// stays void, each named.
const (
	aloneRunLimit     = 180 * time.Second
	aloneCompileLimit = 300 * time.Second
	aloneBudget       = 15 * time.Minute
)

// aloneRetries is one run's retries alone: their long limits, the bound on them together and what they have used of
// it. They run one at a time, so nothing here is guarded.
type aloneRetries struct {
	// runLimit bounds a run of a program, buildLimit a JavaScript compile or a native build, and lowerLimit the
	// lowering that classifies a program. None is ever shorter than the ordinary limit of its command.
	runLimit, buildLimit, lowerLimit, budget, spent time.Duration
	ran                                             []ranAgain
}

// ranAgain is one program that ran again alone: what had timed out, and how long the whole of it took.
type ranAgain struct {
	Path     string   `json:"path"`
	TimedOut []string `json:"timed_out"`
	Seconds  float64  `json:"seconds"`
	// commands is how long each of its commands that had timed out took alone, for the summary.
	commands string
}

// spentAll says no time is left for another run alone.
func (retries *aloneRetries) spentAll() bool { return retries.spent >= retries.budget }

// notRunAgain ends the void reason of a program the bound left no time for.
func (retries *aloneRetries) notRunAgain() string {
	return fmt.Sprintf(", not run again: the retries' %s are spent", retries.budget)
}

// aloneLimits are one run alone's limits, each command cut to what is left of the bound when it starts.
type aloneLimits struct {
	// ordinary is the run's limit outside a run alone, which Node's time is read against.
	run, build, ordinary time.Duration
	deadline             time.Time
	// cut names each command of the latest run that started with less than its long limit, so its timeout says
	// nothing about the program.
	cut map[string]bool
}

// bound is command's limit: long, or what is left before the deadline when that is less.
func (limits *aloneLimits) bound(command string, long time.Duration) time.Duration {
	left := within(long, limits.deadline)
	if left < long {
		limits.cut[command] = true
	}
	return left
}

// within is long cut to what is left before deadline, never zero or less, which would read as no limit.
func within(long time.Duration, deadline time.Time) time.Duration {
	return max(min(long, time.Until(deadline)), time.Nanosecond)
}

// lowerAgain classifies again, alone, each program whose lowering timed out beside the other workers, lower being
// what classifyPrograms returned. One the bound left no time for keeps its class, its void reason saying so.
//
// Mutates: programs, each retried program's compiles and class.
func (retries *aloneRetries) lowerAgain(programs []entry, lower func(record *entry, limits func() time.Duration)) {
	for index := range programs {
		record := &programs[index]
		if record.Class != "compiler-timeout" {
			continue
		}
		if retries.spentAll() {
			record.VoidReason = "compile timeout" + retries.notRunAgain()
			continue
		}
		started := time.Now()
		deadline := started.Add(retries.budget - retries.spent)
		lower(record, func() time.Duration { return within(retries.lowerLimit, deadline) })
		took := time.Since(started)
		retries.spent += took
		retries.ran = append(
			retries.ran,
			ranAgain{Path: record.Path, TimedOut: []string{"compile"}, Seconds: took.Seconds()},
		)
	}
}

// runsAgain says a program's run is set aside to run again alone: a command of it, or of its repair, timed out, and
// it showed no memory error, which is evidence whatever else timed out.
func (record entry) runsAgain() bool {
	return len(record.TimedOut) > 0 && record.memoryError() == nil
}

// runAlone runs record's program again by itself, from before as it was ahead of its first run, work doing what the
// first run did. timedOut names what had timed out. With no time left the first run's record stands, its void reason
// saying so.
//
// Mutates: record the program's entry in the run's report, replaced by the run alone.
func (runner *programRunner) runAlone(
	retries *aloneRetries,
	record *entry,
	before entry,
	timedOut []string,
	work func() error,
) error {
	if retries.spentAll() {
		if record.VoidReason != "" {
			record.VoidReason += retries.notRunAgain()
		}
		return nil
	}
	firstTimedOut := record.TimedOut
	*record = before
	// The deadline counts from where the run's time is taken, so a run cut at it has spent the whole of the bound.
	started := time.Now()
	ordinary, ordinaryCompile := runner.limit, runner.compileLimit
	runner.alone = &aloneLimits{
		run:      retries.runLimit,
		build:    retries.buildLimit,
		ordinary: ordinary,
		deadline: started.Add(retries.budget - retries.spent),
		cut:      map[string]bool{},
	}
	workError := work()
	runner.alone, runner.limit, runner.compileLimit = nil, ordinary, ordinaryCompile
	took := time.Since(started)
	retries.spent += took
	retries.ran = append(retries.ran, ranAgain{
		Path:     record.Path,
		TimedOut: timedOut,
		Seconds:  took.Seconds(),
		commands: commandSeconds(*record, timedOut),
	})
	record.TimedOut, record.Retried = firstTimedOut, true
	// A program and its repair are a run each, and each that had timed out has now run again.
	repair := func(command string) bool { return strings.HasPrefix(command, "repair ") }
	if slices.ContainsFunc(firstTimedOut, repair) {
		runner.retriedRuns++
	}
	if slices.ContainsFunc(firstTimedOut, func(command string) bool { return !repair(command) }) {
		runner.retriedRuns++
	}
	return workError
}

// commandSeconds names how long each of the commands that had timed out took alone. A repair's runs are not kept, so
// they are not named.
func commandSeconds(record entry, timedOut []string) string {
	runs := map[string]*observation{
		"node":               record.Node,
		"javascript compile": record.JavaScriptCompile,
		"javascript":         record.JavaScript,
		"native compile":     record.NativeCompile,
		"native":             record.Native,
	}
	var said []string
	for _, command := range timedOut {
		if run := runs[command]; run != nil {
			said = append(said, fmt.Sprintf("%s %.1f s", command, run.WallSeconds))
		}
	}
	return strings.Join(said, ", ")
}

// lines is what the summary says of the programs that ran again, one line each.
func (retries *aloneRetries) lines() []string {
	var lines []string
	for _, again := range retries.ran {
		line := fmt.Sprintf(
			"ran again alone: %s, whose %s timed out: took %.1f s",
			again.Path,
			strings.Join(again.TimedOut, ", "),
			again.Seconds,
		)
		if again.commands != "" {
			line += " (" + again.commands + ")"
		}
		lines = append(lines, line)
	}
	return lines
}
