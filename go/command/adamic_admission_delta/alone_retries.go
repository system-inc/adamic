package main

import (
	"fmt"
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

// lowerAgain classifies again, alone, each program whose lowering timed out beside the other workers, lower being
// what classifyPrograms returned. One the bound left no time for keeps its class, its void reason saying so.
//
// Mutates: programs each retried program's compiles and class.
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

// runAlone runs record's program again by itself on runner, from before as it was ahead of its first run, work doing
// what the first run did. timedOut names what had timed out. With no time left the first run's record stands, its void
// reason saying so.
//
// Mutates: record the program's entry in the run's report, replaced by the run alone.
func (retries *aloneRetries) runAlone(
	runner *programRunner,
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
	deadline := started.Add(retries.budget - retries.spent)
	workError := runner.underLongLimits(retries.runLimit, retries.buildLimit, deadline, work)
	took := time.Since(started)
	retries.spent += took
	retries.ran = append(retries.ran, ranAgain{
		Path:     record.Path,
		TimedOut: timedOut,
		Seconds:  took.Seconds(),
		commands: commandSeconds(*record, timedOut),
	})
	record.TimedOut, record.Retried = firstTimedOut, true
	runner.countRetried(firstTimedOut)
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
