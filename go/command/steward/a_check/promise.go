package a_check

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"
)

// What one adamic c run of a program said, in the words a program's first line promises them, as run.py's
// aCheckOutcome reads them.
const (
	// checkedClean is a clean result, or a "can't lower ... yet" stop, which refused nothing.
	checkedClean = "checked"
	// refusedOutcome is a refusal, `Adamic 0.1 refuses`, which a first line promises as `refused <rule>`.
	refusedOutcome = "refused"
	// typeErrorOutcome is a type error, ` error TS`, which a first line promises as `type error <code>`.
	typeErrorOutcome = "type error"
	// failedOutcome is any other failure, which no first line promises.
	failedOutcome = "failed"
)

// promisePrefix starts a program's first line when that line promises how adamic c must fail on it.
const promisePrefix = "// a-check:"

// outcomeOf is what an adamic c run that exited exitCode and said said on standard error is, as run.py's
// aCheckOutcome reads it: checked clean, refused, a type error, or failed.
func outcomeOf(exitCode int, said string) string {
	switch {
	case exitCode == 0 || (strings.Contains(said, "can't lower") && strings.Contains(said, " yet")):
		return checkedClean
	case strings.Contains(said, "Adamic 0.1 refuses"):
		return refusedOutcome
	case strings.Contains(said, " error TS"):
		return typeErrorOutcome
	}
	return failedOutcome
}

// meets says whether an outcome keeps a program's promise, as run.py's aCheckMeets judges it: `refused <rule>` must be
// refused with the rule in what adamic said, `type error <code>` must be a type error with `error <code>` in it (any
// type error when it names no code), and no promise must be checked clean.
func meets(promise string, outcome string, said string) bool {
	if rule, promisesRefusal := strings.CutPrefix(promise, refusedOutcome); promisesRefusal {
		return outcome == refusedOutcome && strings.Contains(said, strings.TrimSpace(rule))
	}
	if code, promisesTypeError := strings.CutPrefix(promise, typeErrorOutcome); promisesTypeError {
		code = strings.TrimSpace(code)
		return outcome == typeErrorOutcome && (code == "" || strings.Contains(said, "error "+code))
	}
	return outcome == checkedClean
}

// brokenPromise is the red for a program whose adamic c run, exiting exitCode and saying said, breaks its first line's
// promise, and whether it broke it. The red sits at the first place adamic names in the program, else at the first line
// when that line made the promise, else on the program alone.
func brokenPromise(checked program, exitCode int, said string) (report.Finding, bool) {
	outcome := outcomeOf(exitCode, said)
	if meets(checked.promise, outcome, said) {
		return report.Finding{}, false
	}
	finding := report.Finding{File: new(checked.path), Rule: "ACheckPromise"}
	if line, column, placed := placeIn(said, checked.path); placed {
		finding.Line = new(line)
		finding.Column = new(column)
	} else if checked.promise != "" {
		finding.Line = new(uint64(1))
	}
	words := "adamic c " + checked.path + " " + outcomeWords(outcome)
	if first := firstLine(said); first != "" {
		words += " (" + first + ")"
	}
	if checked.promise == "" {
		finding.Message = words + ", and with no `" + promisePrefix + "` first line it must check clean; fix the " +
			"program, or give it the first line that says how it must fail"
		return finding, true
	}
	finding.Message = fmt.Sprintf("%s, and its first line promises it is %s; fix the program, or its first line "+
		"when it now fails another way", words, checked.promise)
	return finding, true
}

// outcomeWords is an outcome as a finding says it after the command.
func outcomeWords(outcome string) string {
	switch outcome {
	case checkedClean:
		return "checked clean"
	case refusedOutcome:
		return "was refused"
	case typeErrorOutcome:
		return "found a type error"
	}
	return "failed"
}

// The two ways adamic names a place in a program after its path: `<path>:<line>:<column>`, as its own refusals and
// stops say it, and `<path>(<line>,<column>)`, as TypeScript's type errors say it.
var (
	colonPlace       = regexp.MustCompile(`^:(\d+):(\d+)`)
	parenthesesPlace = regexp.MustCompile(`^\((\d+),(\d+)\)`)
)

// placeIn is the first place said names in program, read from a line that names the program by its path, alone or at
// the end of a longer path, and false when no line does.
func placeIn(said string, program string) (line uint64, column uint64, placed bool) {
	for text := range strings.SplitSeq(said, "\n") {
		for start := 0; ; {
			index := strings.Index(text[start:], program)
			if index < 0 {
				break
			}
			index += start
			start = index + len(program)
			if index > 0 && !strings.ContainsAny(text[index-1:index], " /\t") {
				continue
			}
			parts := colonPlace.FindStringSubmatch(text[start:])
			if parts == nil {
				parts = parenthesesPlace.FindStringSubmatch(text[start:])
			}
			if parts == nil {
				continue
			}
			lineNumber, lineError := strconv.ParseUint(parts[1], 10, 64)
			columnNumber, columnError := strconv.ParseUint(parts[2], 10, 64)
			if lineError == nil && columnError == nil && lineNumber > 0 {
				return lineNumber, columnNumber, true
			}
		}
	}
	return 0, 0, false
}

// firstLineKept is how much of adamic's first line a finding says.
const firstLineKept = 300

// firstLine is the first line of what adamic said, trimmed and held to firstLineKept bytes, "" when it said nothing.
func firstLine(said string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(said), "\n")
	first = strings.TrimSpace(first)
	if len(first) > firstLineKept {
		first = first[:firstLineKept]
	}
	return first
}
