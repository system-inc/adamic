package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// followCommand reads where a change stands in Loom's Queue, as a mind follows the one it submitted: its state and its
// place in line, its record, its candidate's unit counts, and its candidate's newest run with that run's verdict once
// one is decided. It reads and never writes: two `GET`s of the Queue, `/changes/<id>` and its events, with the mind's
// own token and the Queue's address read as submit reads them (readQueueAccess), the token in the Authorization header
// alone. It starts no program, so no process of its holds either Queue variable, and like submit it is refused in
// Loom's line before it reads them (lineVariableOf).
const followCommand = "follow"

// followUsage is the command line follow takes.
const followUsage = "follow <change>, a change's id: chg_ and 26 lowercase base32 characters"

// followEventsMostPages is the most pages of a change's events follow reads. A change's own log is a few pages at
// most; one past the bound is refused rather than said from part of its log.
const followEventsMostPages = 100

// followEventsPageSize is the most events the Queue answers in a page, which says another page follows when the
// Queue's answer doesn't say so itself (ahra's LoomApi eventsPageSize).
const followEventsPageSize = 1000

// runFollow is the follow command: refused in the line and for anything but one change's id, then the change and its
// events read from the Queue and said (writeFollowed). Nothing is written until the whole of it is read, so a refusal
// leaves standard output empty. It answers 0 once said, and refusedExitCode for a refusal, the Queue's among them.
func runFollow(arguments []string, environment steward.Environment) int {
	refuse := func(problem string) int {
		// Ignored: the exit code already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward %s: refused: %s\n", followCommand, problem)
		return refusedExitCode
	}
	if name := lineVariableOf(environment.Variables); name != "" {
		return refuse(name + " is set, so this runs in Loom's line, a job's or a builder's, and follow is a mind's " +
			"tool on the mind's own machine: it never runs in the line, and reads no Queue token there")
	}
	if len(arguments) != 1 || !changeIdentifier.MatchString(arguments[0]) {
		return refuse("it takes " + followUsage + ", and was given " + strings.Join(arguments, " "))
	}
	endpoint, token, accessError := readQueueAccess(environment.Variables)
	if accessError != nil {
		return refuse(accessError.Error())
	}
	cancel := context.Background()
	change, changeError := readFollowedChange(cancel, endpoint+"/"+arguments[0], token)
	if changeError != nil {
		return refuse(changeError.Error())
	}
	events, eventsError := readFollowedEvents(cancel, endpoint+"/"+arguments[0]+"/events", token)
	if eventsError != nil {
		return refuse(eventsError.Error())
	}
	if writeError := writeFollowed(environment.StandardOutput, change, events); writeError != nil {
		return refuse(writeError.Error())
	}
	return 0
}

// readFollowedChange reads one change from the Queue at address, its `/changes/<id>`.
func readFollowedChange(cancel context.Context, address string, token string) (queueChangeRead, error) {
	status, _, read, askError := askLoom(cancel, http.MethodGet, address, token, "", nil)
	if askError != nil {
		return queueChangeRead{}, fmt.Errorf("reading %s got no whole answer: %w", address, askError)
	}
	if status != http.StatusOK {
		return queueChangeRead{}, fmt.Errorf("the Queue answered the read of %s with HTTP %d: %s", address, status,
			queueSaid(read))
	}
	var change queueChangeRead
	if decodeError := json.Unmarshal(read, &change); decodeError != nil {
		return queueChangeRead{}, fmt.Errorf("the Queue's answer to the read of %s isn't a change: %w", address,
			decodeError)
	}
	return change, nil
}

// readFollowedEvents reads a change's events from the Queue at address, its `/changes/<id>/events`, every page from
// the first, oldest first, as ahra reads them: each page asked after the sequence the last one reached, the next
// following while the Queue's `X-Loom-Log-More` says one does, or, where it says nothing, while a page is full. A page
// the Queue ended at its examine bound goes on from the row it examined last, its `X-Loom-Log-Scanned`.
func readFollowedEvents(cancel context.Context, address string, token string) ([]queueEvent, error) {
	events := []queueEvent{}
	after := int64(0)
	for range followEventsMostPages {
		page := address + "?after=" + strconv.FormatInt(after, 10)
		status, header, read, askError := askLoom(cancel, http.MethodGet, page, token, "", nil)
		if askError != nil {
			return nil, fmt.Errorf("reading %s got no whole answer: %w", page, askError)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("the Queue answered the read of %s with HTTP %d: %s", page, status, queueSaid(read))
		}
		lines := bufio.NewScanner(bytes.NewReader(read))
		lines.Buffer(nil, queueAnswerMostBytes)
		pageEvents := []queueEvent{}
		for lines.Scan() {
			if len(bytes.TrimSpace(lines.Bytes())) == 0 {
				continue
			}
			var event queueEvent
			if decodeError := json.Unmarshal(lines.Bytes(), &event); decodeError != nil {
				return nil, fmt.Errorf("a line of %s isn't an event: %w", page, decodeError)
			}
			pageEvents = append(pageEvents, event)
		}
		if scanError := lines.Err(); scanError != nil {
			return nil, fmt.Errorf("reading the lines of %s: %w", page, scanError)
		}
		events = append(events, pageEvents...)
		more := header.Get("X-Loom-Log-More")
		hasMore := more == "true" || (more == "" && len(pageEvents) >= followEventsPageSize)
		next := int64(-1)
		if len(pageEvents) > 0 {
			next = pageEvents[len(pageEvents)-1].Sequence
		}
		if scanned, parseError := strconv.ParseInt(header.Get("X-Loom-Log-Scanned"), 10, 64); parseError == nil {
			next = scanned
		}
		if !hasMore || next <= after {
			return events, nil
		}
		after = next
	}
	return nil, fmt.Errorf("the change's events run past %d pages, so its newest run isn't said from part of them",
		followEventsMostPages)
}

// subjectText is an event subject's value as text: an id as it is, a number as its digits, empty for neither.
func subjectText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

// newestRun is the newest run of candidate the change's events show, `future-<candidate>-<n>` with the highest n, and
// the verdict decided on that run, green, red or void, with when, both empty when there is none. A run shows where an
// event of the candidate names it as its run, and where the candidate's `future.built` builds it, the run after its
// attemptsBefore, so a run is known from its build on, before any verdict names it.
func newestRun(candidate string, events []queueEvent) (run string, verdict string, decidedAt string) {
	prefix := "future-" + candidate + "-"
	numbers := []int64{}
	for _, event := range events {
		if subjectText(event.Subject["future"]) != candidate {
			continue
		}
		if digits, isRun := strings.CutPrefix(subjectText(event.Subject["run"]), prefix); isRun {
			if number, parseError := strconv.ParseInt(digits, 10, 64); parseError == nil && number > 0 {
				numbers = append(numbers, number)
			}
		}
		var attemptsBefore int64
		if event.Type == "future.built" && json.Unmarshal(event.Data["attemptsBefore"], &attemptsBefore) == nil {
			numbers = append(numbers, attemptsBefore+1)
		}
	}
	if len(numbers) == 0 {
		return "", "", ""
	}
	run = prefix + strconv.FormatInt(slices.Max(numbers), 10)
	for _, event := range events {
		var decision struct {
			Status string `json:"status"`
		}
		if event.Type == "verdict.decided" && subjectText(event.Subject["run"]) == run &&
			json.Unmarshal(event.Data["decision"], &decision) == nil && decision.Status != "" {
			verdict, decidedAt = decision.Status, event.At
		}
	}
	return run, verdict, decidedAt
}

// writeFollowed writes where change stands: its state and place in line, then its record, its candidate's unit
// counts, and its candidate's newest run with that run's verdict, each on a line of its own, written at once.
func writeFollowed(output io.Writer, change queueChangeRead, events []queueEvent) error {
	if change.Record.Change == "" {
		return errors.New("the Queue's answer names no change")
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%s: %s, position %d in the Queue\n", change.Record.Change, change.State, change.Position)
	fmt.Fprintf(&text, "  sha %s on base %s, owned by %s, submitted %s, %d paths\n", change.Record.Commit,
		change.Record.Base, change.Record.Owner, change.Record.SubmittedAt, len(change.Record.Paths))
	if change.Record.Parent != nil && *change.Record.Parent != "" {
		fmt.Fprintf(&text, "  stacked on %s\n", *change.Record.Parent)
	}
	if change.Record.Supersedes != "" {
		fmt.Fprintf(&text, "  supersedes %s\n", change.Record.Supersedes)
	}
	if change.Candidate == nil || *change.Candidate == "" {
		text.WriteString("  no candidate yet\n")
		_, writeError := io.WriteString(output, text.String())
		return writeError
	}
	candidate := *change.Candidate
	if change.Units == nil {
		fmt.Fprintf(&text, "  candidate %s: no units planned yet\n", candidate)
	} else {
		fmt.Fprintf(&text, "  candidate %s: %d units planned, %d passed, %d failed, %d void\n", candidate,
			change.Units.Planned, change.Units.Passed, change.Units.Failed, change.Units.Void)
	}
	run, verdict, decidedAt := newestRun(candidate, events)
	switch {
	case run == "":
		text.WriteString("  no run yet\n")
	case verdict == "":
		fmt.Fprintf(&text, "  newest run %s: not decided yet\n", run)
	default:
		fmt.Fprintf(&text, "  newest run %s: %s at %s\n", run, verdict, decidedAt)
	}
	_, writeError := io.WriteString(output, text.String())
	return writeError
}
