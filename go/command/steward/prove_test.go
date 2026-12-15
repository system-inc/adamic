package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// standInMind is the mind the stand-in token is bound to, as `LOOM_MIND` names it.
const standInMind = "system_adamic_codebase"

// standInJob is the stand-in Zach's answer to an ask it queued, as Jobs answers one.
const standInJob = `{"id":"J-abc1234","state":"Queued","place":{"position":3,"ahead":2}}`

// standInTitle is what the tests' proof job proves.
const standInTitle = "steward prove: the stand-in's proof"

// proofBranch is landingBranch with one more commit on work holding a proof script and extra, each path with its
// content, and origin's main fetched into its remote-tracking reference for real, since a replayed fetch writes no
// reference and the push hook's rules read the commit against it. It answers the clone and the commit.
func proofBranch(test *testing.T, extra map[string]string) (gate_fixture.Repository, string) {
	test.Helper()
	made, _ := landingBranch(test)
	files := map[string]string{"proof/check.sh": "set -eu\necho proved\n"}
	maps.Copy(files, extra)
	commit := made.Commit(files)
	made.Git("fetch", "--quiet", "origin", "+refs/heads/main:"+mainRemoteReference)
	return made, commit
}

// proveVariables are the variables a test's prove runs with: git's from submitGitVariables, the token, the mind it is
// bound to, Jobs' address, and the Queue's, which prove never reads and no child of it may hold either.
func proveVariables(jobsAddress string) map[string]string {
	return submitGitVariables(map[string]string{
		queueTokenVariable:   standInToken,
		mindVariable:         standInMind,
		jobsAddressVariable:  jobsAddress,
		queueAddressVariable: "https://queue.example.invalid",
	})
}

// Prove asks Zach for a proof job at the commit, its script behind steward's fixed sealed opening, once the commit is
// pushed, never forced, to its own branch on origin: the body exactly the keys Zach takes and no owner or machine, the
// token in the Authorization header alone, `X-Loom-Mind` naming the mind, and the job's id and place said as its last
// line. bash parses the script first, and no process prove starts holds any Loom variable. Mutants: the scrub dropped;
// an owner, then a machine, written into the body; the mind's header dropped; the push skipped.
func TestProveAsksZachForAProofJobAtTheCommitPushedToABranchOfItsOwn(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, commit := proofBranch(test, nil)
		jobs := newLoomStandIn(test, http.StatusAccepted, standInJob)
		spied, children := spiedTools(*tools)
		environment, standardOutput, standardError := submitEnvironment(made.Root, proveVariables(jobs.address()),
			spied)
		exitCode := runProve([]string{"--task", "abc123", "--title", standInTitle, "--script", "proof/check.sh",
			"--size=F64", "--ceiling", "45m"}, environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != 0 || !strings.HasSuffix(standardOutput.String(), "J-abc1234 queued, position 3, 2 ahead\n") ||
			strings.Contains(said, standInToken) {
			test.Fatalf("prove exited %d and said\n%s\nwant 0, the job's place last and never the token", exitCode,
				said)
		}
		requests, bodies := jobs.received()
		if len(requests) != 1 {
			test.Fatalf("Zach was sent %d requests, want 1", len(requests))
		}
		request := requests[0]
		if request.Method != http.MethodPost || request.URL.Path != "/jobs" || request.URL.RawQuery != "" ||
			request.Header.Get("Authorization") != "Bearer "+standInToken ||
			request.Header.Get("X-Loom-Mind") != standInMind {
			test.Errorf("Zach was sent %s %s with the mind %q, want POST /jobs, the token as its bearer and %s",
				request.Method, request.URL, request.Header.Get("X-Loom-Mind"), standInMind)
		}
		var body map[string]json.RawMessage
		if decodeError := json.Unmarshal(bodies[0], &body); decodeError != nil {
			test.Fatalf("the ask isn't a JSON object: %v\n%s", decodeError, bodies[0])
		}
		wantKeys := []string{"at", "atOnGitHub", "ceilingSeconds", "command", "kind", "size", "task", "title"}
		if keys := slices.Sorted(maps.Keys(body)); !slices.Equal(keys, wantKeys) {
			test.Errorf("the ask holds %v, want %v and no owner or machine\n%s", keys, wantKeys, bodies[0])
		}
		want := `{"kind":"proof","command":"source /opt/adamic-block/environment.sh && source ` +
			`go/setup/sandboxed-job.sh && sandboxed_repositories && bash ` +
			`proof/check.sh","task":"abc123","title":"` + standInTitle +
			`","at":{"repository":"adamic","sha":"` + commit + `"},"atOnGitHub":true,"size":"F64",` +
			`"ceilingSeconds":2700}`
		if string(bodies[0]) != want {
			test.Errorf("the ask is\n%s\nwant\n%s", bodies[0], want)
		}

		branch := "proof/abc123-" + commit[:12]
		pushes := []string{}
		parsed := false
		for _, child := range children() {
			for _, entry := range child.Variables {
				// The four names spelled here rather than read through the code under test, so a scrub that stops
				// knowing them can't blind this check too.
				name, _, _ := strings.Cut(entry, "=")
				if slices.Contains([]string{"LOOM_CLIENT_TOKEN", "LOOM_QUEUE_URL", "LOOM_JOBS_URL", "LOOM_MIND"},
					name) {
					test.Errorf("%s %v was handed %s", filepath.Base(child.Path), child.Arguments, name)
				}
			}
			if slices.ContainsFunc(child.Arguments, func(argument string) bool {
				return strings.Contains(argument, standInToken)
			}) {
				test.Errorf("%s was handed the token as an argument", filepath.Base(child.Path))
			}
			parsed = parsed || (filepath.Base(child.Path) == "bash" && slices.Equal(child.Arguments, []string{"-n"}))
			if len(child.Arguments) > 0 && child.Arguments[0] == "push" {
				pushes = append(pushes, strings.Join(child.Arguments, " "))
			}
		}
		if !parsed {
			test.Errorf("bash -n never read the script")
		}
		if wantPushes := []string{"push origin " + commit + ":refs/heads/" + branch}; !slices.Equal(pushes,
			wantPushes) {
			test.Errorf("prove pushed %v, want %v", pushes, wantPushes)
		}
	})
}

// A dry run pushes nothing and asks Zach with `?dry=1`, which queues nothing, saying the row Zach would queue.
// Mutant: the dry run's query dropped, so it queues.
func TestProvesDryRunPushesNothingAndQueuesNothing(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, _ := proofBranch(test, nil)
		jobs := newLoomStandIn(test, http.StatusOK, `{"kind":"proof","state":"Queued"}`)
		spied, children := spiedTools(*tools)
		environment, standardOutput, standardError := submitEnvironment(made.Root, proveVariables(jobs.address()),
			spied)
		exitCode := runProve([]string{"--task", "abc123", "--title", standInTitle, "--script", "proof/check.sh",
			"--dry-run"}, environment)
		if exitCode != 0 || !strings.Contains(standardOutput.String(), "a dry run, so nothing is queued") {
			test.Fatalf("a dry run exited %d and said\n%s%s", exitCode, standardOutput.String(),
				standardError.String())
		}
		if requests, _ := jobs.received(); len(requests) != 1 || requests[0].URL.RawQuery != "dry=1" {
			test.Errorf("a dry run sent Zach %d requests, want one asking dry=1", len(requests))
		}
		for _, child := range children() {
			if len(child.Arguments) > 0 && child.Arguments[0] == "push" {
				test.Errorf("a dry run pushed: git %s", strings.Join(child.Arguments, " "))
			}
		}
	})
}

// Prove refuses a commit holding what the public push hook refuses, naming each path, and a script the commit
// doesn't track, pushing nothing and asking nothing either way. Mutants: the push hook's check dropped; a script the
// commit doesn't track accepted.
func TestProveRefusesACommitThePushHookRefusesAndAScriptItDoesntTrack(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, _ := proofBranch(test, map[string]string{"data/rows.csv": "a,b\n1,2\n"})
		jobs := newLoomStandIn(test, http.StatusAccepted, standInJob)
		spied, children := spiedTools(*tools)
		for _, example := range []struct {
			script string
			says   string
		}{
			{script: "proof/check.sh", says: "holds what the public push hook refuses"},
			{script: "proof/absent.sh", says: "proof/absent.sh is no tracked file at"},
		} {
			environment, standardOutput, standardError := submitEnvironment(made.Root,
				proveVariables(jobs.address()), spied)
			exitCode := runProve([]string{"--task", "abc123", "--title", standInTitle, "--script", example.script},
				environment)
			if exitCode != refusedExitCode || !strings.Contains(standardError.String(), example.says) {
				test.Errorf("prove of %s exited %d and said\n%s%s\nwant %d and %q", example.script, exitCode,
					standardOutput.String(), standardError.String(), refusedExitCode, example.says)
			}
			if example.script == "proof/check.sh" && !strings.Contains(standardError.String(), "data/rows.csv (") {
				test.Errorf("the refusal names no data/rows.csv\n%s", standardError.String())
			}
		}
		if requests, _ := jobs.received(); len(requests) != 0 {
			test.Errorf("a refused prove asked Zach %d times", len(requests))
		}
		for _, child := range children() {
			if len(child.Arguments) > 0 && child.Arguments[0] == "push" {
				test.Errorf("a refused prove pushed: git %s", strings.Join(child.Arguments, " "))
			}
		}
	})
}

// Prove is refused, starting no program and asking nothing, in Loom's line before it reads any Loom variable, for a
// command line out of form, and without the token, the mind it is bound to or an address it may be sent to; no
// refusal says the token. Mutant: the refusal in the line dropped.
func TestProveIsRefusedInTheLineAndForWhatItCantAsk(test *testing.T) {
	test.Parallel()
	jobs := newLoomStandIn(test, http.StatusAccepted, standInJob)
	whole := []string{"--task", "abc123", "--title", standInTitle, "--script", "proof/check.sh"}
	with := func(name string, value string) map[string]string {
		variables := proveVariables(jobs.address())
		variables[name] = value
		return variables
	}
	without := func(name string) map[string]string {
		variables := proveVariables(jobs.address())
		delete(variables, name)
		return variables
	}
	for _, example := range []struct {
		arguments []string
		variables map[string]string
		says      string
	}{
		{arguments: whole, variables: with("LOOM_JOB_STARTED", "set"), says: "LOOM_JOB_STARTED is set"},
		{arguments: whole, variables: with("ADAMIC_BUILD_ROOT", "set"), says: "ADAMIC_BUILD_ROOT is set"},
		{arguments: whole[:4], variables: with("HOME", "home"), says: "--task, --title and --script are each needed"},
		{arguments: append(slices.Clone(whole), "--size", "F32"), variables: with("HOME", "home"),
			says: "--size takes one of H8, F16, F64"},
		{arguments: append(slices.Clone(whole), "--ceiling", "soon"), variables: with("HOME", "home"),
			says: "--ceiling takes a length"},
		{arguments: []string{"--task", "abc123", "--title", "ab", "--script", "proof/check.sh"},
			variables: with("HOME", "home"), says: "--title says what the job proves"},
		{arguments: []string{"--task", "abc123", "--title", standInTitle, "--script", "../check.sh"},
			variables: with("HOME", "home"), says: "--script takes a path relative to the tree's root"},
		{arguments: append(slices.Clone(whole), "--on", "Home"), variables: with("HOME", "home"),
			says: `"--on" is none of its flags`},
		{arguments: whole, variables: without(mindVariable), says: "LOOM_MIND names the mind"},
		{arguments: whole, variables: with(mindVariable, "Kirk Mac"), says: "LOOM_MIND names the mind"},
		{arguments: whole, variables: without(queueTokenVariable), says: "LOOM_CLIENT_TOKEN is unset or empty"},
		{arguments: whole, variables: with(jobsAddressVariable, "http://jobs.example.invalid"),
			says: "only over https"},
	} {
		ran := false
		environment, standardOutput, standardError := submitEnvironment(test.TempDir(), example.variables,
			refusingTools(&ran))
		exitCode := runProve(example.arguments, environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != refusedExitCode || ran || !strings.Contains(standardError.String(), example.says) ||
			strings.Contains(said, standInToken) {
			test.Errorf("prove %v exited %d having run a program %t, want %d, none, and %q without the token\n%s",
				example.arguments, exitCode, ran, refusedExitCode, example.says, said)
		}
	}
	if requests, _ := jobs.received(); len(requests) != 0 {
		test.Errorf("a refused prove asked Zach %d times", len(requests))
	}
}

// Zach's refusal is said in its words, and a 5xx or no answer at all as one to look before asking again, since an
// ask has no key a second could be told from the first by.
func TestProveSaysZachsRefusalAndNoAnswerApart(test *testing.T) {
	test.Parallel()
	refusing := newLoomStandIn(test, http.StatusForbidden, `{"error":"a Line rung isn't this mind's to ask"}`)
	failing := newLoomStandIn(test, http.StatusBadGateway, `{"error":"down"}`)
	// silent is a Zach that takes the connection and closes it without a word. It stays open for the test's life
	// rather than being closed for its address, since a closed address is free for a parallel test's stand-in to
	// take, which would answer the ask that was meant to get none.
	silent := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		hijacker, isHijacker := writer.(http.Hijacker)
		if !isHijacker {
			test.Errorf("the silent stand-in's writer can't hand over its connection")
			return
		}
		connection, _, hijackError := hijacker.Hijack()
		if hijackError != nil {
			test.Errorf("the silent stand-in couldn't take its connection: %v", hijackError)
			return
		}
		// Ignored: the close is the whole answer, and one that fails leaves the ask unanswered all the same.
		_ = connection.Close()
	}))
	test.Cleanup(silent.Close)
	for _, example := range []struct {
		address string
		says    string
	}{
		{address: refusing.address(), says: "Zach refused the job, HTTP 403: a Line rung isn't this mind's to ask"},
		{address: failing.address(), says: "Zach gave no answer; look before asking again: HTTP 502"},
		{address: silent.URL, says: "Zach gave no answer; look before asking again: "},
	} {
		said, problem := askJobs(context.Background(), example.address+"/jobs", standInToken, standInMind,
			jobAsk{Kind: "proof"}, false)
		if said != "" || !strings.HasPrefix(problem, example.says) || strings.Contains(problem, standInToken) {
			test.Errorf("asking %s said %q and %q, want only %q and never the token", example.address, said,
				problem, example.says)
		}
	}
}
