package main

import (
	"net/http"
	"strings"
	"testing"
)

// The change the follow tests read, its candidate, and the change it stacks on.
const (
	followedChange    = "chg_0123456789abcdefghjkmnpqrs"
	followedCandidate = "f0e1d2c3b4a5"
	followedParent    = "chg_abcdefghjkmnpqrstvwxyz0123"
)

// followedRecord is the stand-in Queue's answer to a read of followedChange, its candidate's units counted when
// planned is true.
func followedRecord(candidate string, isPlanned bool) string {
	future := "null"
	if candidate != "" {
		future = `"` + candidate + `"`
	}
	units := "null"
	if isPlanned {
		units = `{"planned":120,"passed":80,"failed":1,"void":0}`
	}
	return `{"record":{"change":"` + followedChange + `","sha":"` + strings.Repeat("a", 40) + `","base":"` +
		strings.Repeat("b", 40) + `","owner":"system_adamic_codebase","paths":["README.md","tools/run.sh"],` +
		`"parent":"` + followedParent + `","fixesRed":null,"submittedAt":"2026-12-09T09:00:00Z"},` +
		`"state":"testing","position":3,"future":` + future + `,"units":` + units + `}`
}

// Follow reads the change and every page of its events with two kinds of `GET` and nothing else, the mind's token as
// the bearer, starting no program, and says its state, place, record, units and newest run: the highest its candidate's
// events show, a run known from its build before any verdict names it, so a red on an earlier run isn't said as the
// change's. Another candidate's runs are none of its. Mutants: a write in place of the read; the oldest run said in
// place of the newest; the events read only to their first page.
func TestFollowSaysWhereAChangeStandsAndItsNewestRun(test *testing.T) {
	test.Parallel()
	run := func(number string) string { return `"future-` + followedCandidate + `-` + number + `"` }
	queue := newQueueStandInAnswering(test, func(request *http.Request) (int, http.Header, string) {
		switch request.URL.Path + "?" + request.URL.RawQuery {
		case "/changes/" + followedChange + "?":
			return http.StatusOK, nil, followedRecord(followedCandidate, true)
		case "/changes/" + followedChange + "/events?after=0":
			return http.StatusOK, http.Header{"X-Loom-Log-More": {"true"}}, strings.Join([]string{
				`{"seq":10,"at":"2026-12-09T09:00:00Z","type":"change.submitted","subject":{"change":"` +
					followedChange + `"},"data":{}}`,
				`{"seq":11,"at":"2026-12-09T09:05:00Z","type":"future.built","subject":{"change":"` +
					followedChange + `","future":"` + followedCandidate + `"},"data":{"attemptsBefore":0}}`,
			}, "\n") + "\n"
		case "/changes/" + followedChange + "/events?after=11":
			return http.StatusOK, http.Header{"X-Loom-Log-More": {"false"}}, strings.Join([]string{
				`{"seq":20,"at":"2026-12-09T09:30:00Z","type":"verdict.decided","subject":{"future":"` +
					followedCandidate + `","run":` + run("1") + `},"data":{"decision":{"status":"red"}}}`,
				`{"seq":21,"at":"2026-12-09T09:35:00Z","type":"future.built","subject":{"future":"` +
					followedCandidate + `"},"data":{"attemptsBefore":1}}`,
				`{"seq":22,"at":"2026-12-09T09:40:00Z","type":"verdict.decided","subject":{"future":"other",` +
					`"run":"future-other-9"},"data":{"decision":{"status":"green"}}}`,
			}, "\n") + "\n"
		}
		return http.StatusNotFound, nil, `{"error":"no such change endpoint"}`
	})
	ran := false
	environment, standardOutput, standardError := submitEnvironment(test.TempDir(), map[string]string{
		queueTokenVariable:   standInToken,
		queueAddressVariable: queue.address(),
	}, refusingTools(&ran))
	exitCode := runFollow([]string{followedChange}, environment)
	want := followedChange + ": testing, position 3 in the Queue\n" +
		"  sha " + strings.Repeat("a", 40) + " on base " + strings.Repeat("b", 40) +
		", owned by system_adamic_codebase, submitted 2026-12-09T09:00:00Z, 2 paths\n" +
		"  stacked on " + followedParent + "\n" +
		"  candidate " + followedCandidate + ": 120 units planned, 80 passed, 1 failed, 0 void\n" +
		"  newest run future-" + followedCandidate + "-2: not decided yet\n"
	if exitCode != 0 || standardOutput.String() != want || ran {
		test.Errorf("follow exited %d having run a program %t and said\n%s\nwant 0, none and\n%s\n%s", exitCode, ran,
			standardOutput.String(), want, standardError.String())
	}
	requests, bodies := queue.received()
	wantAsked := []string{
		"/changes/" + followedChange + "?",
		"/changes/" + followedChange + "/events?after=0",
		"/changes/" + followedChange + "/events?after=11",
	}
	if len(requests) != len(wantAsked) {
		test.Fatalf("follow sent the Queue %d requests, want %d", len(requests), len(wantAsked))
	}
	for index, request := range requests {
		asked := request.URL.Path + "?" + request.URL.RawQuery
		if request.Method != http.MethodGet || asked != wantAsked[index] || len(bodies[index]) != 0 ||
			request.Header.Get("Authorization") != "Bearer "+standInToken {
			test.Errorf("request %d was %s %s with %d bytes of body, want a GET of %s with the token as its bearer "+
				"and no body", index, request.Method, asked, len(bodies[index]), wantAsked[index])
		}
	}
}

// A change the Queue hasn't built yet is said with no candidate and no run.
func TestFollowSaysAChangeWithNoCandidateYet(test *testing.T) {
	test.Parallel()
	queue := newQueueStandInAnswering(test, func(request *http.Request) (int, http.Header, string) {
		if strings.HasSuffix(request.URL.Path, "/events") {
			return http.StatusOK, nil, ""
		}
		return http.StatusOK, nil, followedRecord("", false)
	})
	ran := false
	environment, standardOutput, standardError := submitEnvironment(test.TempDir(), map[string]string{
		queueTokenVariable:   standInToken,
		queueAddressVariable: queue.address(),
	}, refusingTools(&ran))
	exitCode := runFollow([]string{followedChange}, environment)
	if exitCode != 0 || !strings.HasSuffix(standardOutput.String(), "  stacked on "+followedParent+
		"\n  no candidate yet\n") {
		test.Errorf("follow exited %d and said\n%s\nwant 0 and no candidate\n%s", exitCode, standardOutput.String(),
			standardError.String())
	}
}

// Follow is refused, saying nothing on standard output and never the token: in Loom's line before it reads the
// Queue's variables, as submit is; for anything but one change's id; without its token; and when the Queue refuses
// the read, in the Queue's words. Mutant: the refusal in the line dropped.
func TestFollowIsRefusedInTheLineForAnythingButAChangeAndWhenTheQueueRefuses(test *testing.T) {
	test.Parallel()
	queue := newQueueStandIn(test, http.StatusNotFound, `{"error":"no such change"}`)
	reached := map[string]string{queueTokenVariable: standInToken, queueAddressVariable: queue.address()}
	for _, example := range []struct {
		arguments []string
		variables map[string]string
		says      string
	}{
		{
			arguments: []string{followedChange},
			variables: map[string]string{
				"LOOM_JOB_STARTED":   "set by the line",
				queueTokenVariable:   standInToken,
				queueAddressVariable: queue.address(),
			},
			says: "LOOM_JOB_STARTED is set",
		},
		{variables: reached, says: "it takes follow <change>"},
		{arguments: []string{"main"}, variables: reached, says: "and was given main"},
		{arguments: []string{followedChange, followedParent}, variables: reached, says: "it takes follow <change>"},
		{
			arguments: []string{followedChange},
			variables: map[string]string{queueAddressVariable: queue.address()},
			says:      "LOOM_CLIENT_TOKEN is unset or empty",
		},
		{arguments: []string{followedChange}, variables: reached, says: "with HTTP 404: no such change"},
	} {
		ran := false
		environment, standardOutput, standardError := submitEnvironment(test.TempDir(), example.variables,
			refusingTools(&ran))
		exitCode := runFollow(example.arguments, environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != refusedExitCode || standardOutput.Len() != 0 || ran ||
			!strings.Contains(standardError.String(), example.says) || strings.Contains(said, standInToken) {
			test.Errorf("follow %v exited %d and said\n%s\nwant %d, nothing on standard output, and %q without the "+
				"token", example.arguments, exitCode, said, refusedExitCode, example.says)
		}
	}
	if requests, _ := queue.received(); len(requests) != 1 {
		test.Errorf("the refused follows sent the Queue %d requests, want the one read it refused", len(requests))
	}
}
