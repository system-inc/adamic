package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// standInToken stands for a mind's Loom client token in every test of submit; no test reads a real one.
const standInToken = "stand-in-token-of-no-mind"

// standInAnswer is the stand-in Queue's answer to a change it took, as the Queue answers one.
const standInAnswer = `{"change":"chg_0123456789abcdefghjkmnpqrs","state":"queued","position":2}`

// The changes a test's submit stacks on and supersedes, as the Queue names changes.
const (
	standInParent     = "chg_abcdefghjkmnpqrstvwxyz0123"
	standInSuperseded = "chg_zyxwvtsrqpnmkjhgfedcba9876"
)

// standInBranch is the branch the library names for the task and title the tests submit, and standInKept the branch
// it keeps the mind's branch on.
const (
	standInBranch = "change/abc123-steward-a-stand-in-change"
	standInKept   = "kept/" + standInBranch
)

// submitGitVariables are the variables submit's programs run with in a test: git's environment from toolchain, which
// reads no configuration but the repository's own, so nothing of the machine's git reaches the test, with an identity
// and clock of the test's, so the landing cut is the same commit wherever the test runs, and own laid over them.
func submitGitVariables(own map[string]string) map[string]string {
	variables := map[string]string{}
	for _, entry := range toolchain.GitEnvironment("TZ=UTC", "GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z") {
		name, value, _ := strings.Cut(entry, "=")
		variables[name] = value
	}
	maps.Copy(variables, own)
	return variables
}

// variableEntries are variables as a program is handed them, each `NAME=value`, sorted by name.
func variableEntries(variables map[string]string) []string {
	entries := []string{}
	for _, name := range slices.Sorted(maps.Keys(variables)) {
		entries = append(entries, name+"="+variables[name])
	}
	return entries
}

// submitEnvironment is the environment a test runs submit in, at root, with variables and tools, and the two
// buffers its standard output and standard error are written to.
func submitEnvironment(
	root string,
	variables map[string]string,
	tools steward.ToolRunner,
) (steward.Environment, *bytes.Buffer, *bytes.Buffer) {
	standardOutput := &bytes.Buffer{}
	standardError := &bytes.Buffer{}
	return steward.Environment{
		StandardOutput:   standardOutput,
		StandardError:    standardError,
		Variables:        variables,
		WorkingDirectory: root,
		Now:              time.Now,
		Tools:            tools,
	}, standardOutput, standardError
}

// spiedTools is tools with every command it is handed kept, for a test to read what each child of submit was given.
func spiedTools(tools steward.ToolRunner) (steward.ToolRunner, func() []steward.ToolCommand) {
	var mutex sync.Mutex
	var commands []steward.ToolCommand
	spied := steward.ToolRunner{
		Find: tools.Find,
		Run: func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			mutex.Lock()
			commands = append(commands, command)
			mutex.Unlock()
			return tools.Run(cancel, command)
		},
	}
	return spied, func() []steward.ToolCommand {
		mutex.Lock()
		defer mutex.Unlock()
		return slices.Clone(commands)
	}
}

// refusingTools is a runner that runs nothing and marks ran when asked, for a test that wants submit to start no
// program at all.
//
// Mutates: ran the caller's mark, set once submit asked for a program, which is what the caller reads it for.
func refusingTools(ran *bool) steward.ToolRunner {
	return steward.ToolRunner{
		Find: func(string) (string, error) {
			*ran = true
			return "", errors.New("this test runs no program")
		},
		Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
			*ran = true
			return steward.ToolExit{Code: -1}, errors.New("this test runs no program")
		},
	}
}

// landingBranch is a repository standing for a mind's clone, its origin a bare repository under the test's temporary
// directory, never a remote one: main of three files pushed to that origin, then checked out on work, a branch of
// three commits on main that changes one file, adds one and removes one. It answers the clone and main's tip.
func landingBranch(test *testing.T) (gate_fixture.Repository, string) {
	test.Helper()
	origin := filepath.Join(test.TempDir(), "origin.git")
	made := gate_fixture.NewRepository(test)
	made.Git("init", "--quiet", "--bare", origin)
	made.Git("symbolic-ref", "HEAD", "refs/heads/main")
	mainTip := made.Commit(map[string]string{
		"README.md":    "Run tools/run.sh first.\n",
		"tools/run.sh": "echo run\n",
		"notes/old.md": "kept\n",
	})
	made.Git("remote", "add", "origin", origin)
	made.Git("push", "--quiet", "origin", "main")
	made.Git("checkout", "--quiet", "-b", "work")
	made.Commit(map[string]string{"tools/run.sh": "echo run again\n"})
	made.Commit(map[string]string{"notes/new.md": "new\n"})
	made.Commit(nil, "README.md")
	return made, mainTip
}

// landingObjects writes the two commits the library's submit makes of landingBranch's head for the stand-in title,
// as objects alone that no ref holds: the landing, the head's tree on main's tip, and the preflight's merge of it onto
// main's tip, made as the library makes each, with its messages and identities and the test's clock. A replayed
// commit-tree writes nothing, and the preflight kit reads its merge's history from the repository's own objects rather
// than through a tool, so a replay finds them only once the fixture has written them; a recording's run writes each
// again as the same object. It answers the landing.
func landingObjects(test *testing.T, made gate_fixture.Repository, mainTip string) string {
	test.Helper()
	tree := made.Git("rev-parse", "HEAD^{tree}")
	landing := made.Git("commit-tree", "-p", mainTip, "-m", "steward: a stand-in change (#abc123)\n\nThe 3 commits it "+
		"squashes, oldest first, kept on origin as "+standInKept+":\n\n- change\n- change\n- change", tree)
	merging := toolchain.GitCommandIn(made.Root, "commit-tree", "--no-gpg-sign", "-p", mainTip, "-p", landing, "-m",
		"Merge pull request #0 from "+standInBranch+"\n\nsteward: a stand-in change (#abc123)", tree)
	merging.Env = append(merging.Env, "TZ=UTC", "GIT_AUTHOR_NAME=submit preflight",
		"GIT_AUTHOR_EMAIL=preflight@submit.invalid", "GIT_COMMITTER_NAME=submit preflight",
		"GIT_COMMITTER_EMAIL=preflight@submit.invalid", "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	if output, mergeError := merging.CombinedOutput(); mergeError != nil {
		test.Fatalf("writing the preflight's merge: %v\n%s", mergeError, output)
	}
	return landing
}

// Submit squashes the mind's branch into one commit on main's tip, keeps the branch on origin, pushes the landing to a
// branch of its own, and posts it to the Queue as the mind: the token in the Authorization header and nowhere else,
// the body the landing, main's tip as its base and the paths it changes, with --parent, --supersedes and --large, and
// no owner, which is the token's. The Queue's answer is the last line said. No process submit started, the library's
// git and the opener's among them, was handed either Queue variable. Mutants: the scrub dropped, so a child sees
// `LOOM_CLIENT_TOKEN`; an owner written into the body.
func TestSubmitSquashesABranchOntoMainsTipAndPostsItToTheQueueAsTheMind(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, mainTip := landingBranch(test)
		head := made.Git("rev-parse", "HEAD")
		landing := landingObjects(test, made, mainTip)
		queue := newLoomStandIn(test, http.StatusCreated, standInAnswer)
		spied, children := spiedTools(*tools)
		environment, standardOutput, standardError := submitEnvironment(made.Root, submitGitVariables(map[string]string{
			queueTokenVariable:   standInToken,
			queueAddressVariable: queue.address(),
		}), spied)
		exitCode := runSubmit([]string{
			"--task", "abc123", "--title", "steward: a stand-in change", "--parent", standInParent,
			"--supersedes=" + standInSuperseded, "--large", "one rename across the tree",
		}, environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != 0 {
			test.Fatalf("submit exited %d, want 0\n%s", exitCode, said)
		}
		lines := strings.Split(strings.TrimSpace(standardOutput.String()), "\n")
		if last := lines[len(lines)-1]; last != "chg_0123456789abcdefghjkmnpqrs queued, position 2 in the Queue" {
			test.Errorf("submit's last line is %q, want the Queue's change and place\n%s", last, said)
		}
		if strings.Contains(said, standInToken) {
			test.Errorf("submit said the token\n%s", said)
		}

		requests, bodies := queue.received()
		if len(requests) != 1 {
			test.Fatalf("the Queue was sent %d requests, want 1\n%s", len(requests), said)
		}
		request := requests[0]
		if request.Method != http.MethodPost || request.URL.Path != "/changes" || request.URL.RawQuery != "" {
			test.Errorf("the Queue was sent %s %s, want POST /changes and no query", request.Method, request.URL)
		}
		if authorization := request.Header.Get("Authorization"); authorization != "Bearer "+standInToken {
			test.Errorf("the request's Authorization is %q, want the mind's token as its bearer", authorization)
		}
		if mind := request.Header.Get("X-Loom-Mind"); mind != "" {
			test.Errorf("the request names the mind %q, and the owner is the token's alone", mind)
		}
		var body map[string]json.RawMessage
		if decodeError := json.Unmarshal(bodies[0], &body); decodeError != nil {
			test.Fatalf("the body isn't a JSON object: %v\n%s", decodeError, bodies[0])
		}
		wantKeys := []string{"base", "large", "parent", "paths", "sha", "supersedes"}
		if keys := slices.Sorted(maps.Keys(body)); !slices.Equal(keys, wantKeys) {
			test.Errorf("the body holds %v, want %v and no owner, which is the token's\n%s", keys, wantKeys, bodies[0])
		}
		var change struct {
			Commit     string   `json:"sha"`
			Base       string   `json:"base"`
			Paths      []string `json:"paths"`
			Parent     string   `json:"parent"`
			Supersedes string   `json:"supersedes"`
			Large      string   `json:"large"`
		}
		if decodeError := json.Unmarshal(bodies[0], &change); decodeError != nil {
			test.Fatalf("the body doesn't read as a change: %v\n%s", decodeError, bodies[0])
		}
		if change.Base != mainTip {
			test.Errorf("the body's base is %s, want main's tip %s", change.Base, mainTip)
		}
		if wantPaths := []string{"README.md", "notes/new.md", "tools/run.sh"}; !slices.Equal(change.Paths, wantPaths) {
			test.Errorf("the body's paths are %v, want %v", change.Paths, wantPaths)
		}
		if change.Parent != standInParent || change.Supersedes != standInSuperseded ||
			change.Large != "one rename across the tree" {
			test.Errorf("the body's parent, supersedes and large are %q, %q and %q", change.Parent,
				change.Supersedes, change.Large)
		}
		if change.Commit != landing || !strings.Contains(said, "pushed "+landing[:12]+" to origin's "+standInBranch) {
			test.Errorf("the body's sha is %q, want the landing %s pushed to origin's %s, never the head %s\n%s",
				change.Commit, landing, standInBranch, head, said)
		}

		pushes := []string{}
		for _, child := range children() {
			for _, entry := range child.Variables {
				// The ruling's names, spelled here rather than read through the code under test, so a scrub that
				// stops knowing them can't blind this check too.
				if name, _, _ := strings.Cut(entry, "="); name == "LOOM_CLIENT_TOKEN" || name == "LOOM_QUEUE_URL" {
					test.Errorf("%s %v was handed %s", filepath.Base(child.Path), child.Arguments, name)
				}
			}
			if slices.ContainsFunc(child.Arguments, func(argument string) bool {
				return strings.Contains(argument, standInToken)
			}) {
				test.Errorf("%s was handed the token as an argument", filepath.Base(child.Path))
			}
			if len(child.Arguments) > 0 && child.Arguments[0] == "push" {
				pushes = append(pushes, strings.Join(child.Arguments, " "))
			}
		}
		wantPushes := []string{
			"push origin " + head + ":refs/heads/" + standInKept,
			"push origin " + landing + ":refs/heads/" + standInBranch,
		}
		if !slices.Equal(pushes, wantPushes) {
			test.Errorf("submit pushed\n%s\nwant\n%s", strings.Join(pushes, "\n"), strings.Join(wantPushes, "\n"))
		}
	})
}

// A dry run cuts the landing and runs every check, and pushes nothing and posts nothing; it needs no token, so a mind
// tries one before it holds one.
func TestSubmitsDryRunCutsAndChecksTheLandingAndPushesAndPostsNothing(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, mainTip := landingBranch(test)
		landingObjects(test, made, mainTip)
		queue := newLoomStandIn(test, http.StatusCreated, standInAnswer)
		spied, children := spiedTools(*tools)
		environment, standardOutput, standardError := submitEnvironment(made.Root, submitGitVariables(map[string]string{
			queueAddressVariable: queue.address(),
		}), spied)
		exitCode := runSubmit([]string{"--task", "abc123", "--title", "steward: a stand-in change", "--dry-run"},
			environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != 0 || !strings.Contains(standardOutput.String(), "a dry run, so nothing pushed") {
			test.Fatalf("a dry run exited %d, want 0 and a dry run's line\n%s", exitCode, said)
		}
		if requests, _ := queue.received(); len(requests) != 0 {
			test.Errorf("a dry run sent the Queue %d requests, want none", len(requests))
		}
		for _, child := range children() {
			if len(child.Arguments) > 0 && child.Arguments[0] == "push" {
				test.Errorf("a dry run pushed: git %s", strings.Join(child.Arguments, " "))
			}
		}
	})
}

// The opener posts a landing only when its one parent is main's tip as fetched: a commit with a second parent is
// refused naming both, and nothing is posted, while the same tree on main's tip alone is posted. Mutant: the parents
// read only for main's tip among them, so a second parent goes unseen.
func TestTheQueueOpenerPostsOnlyALandingWhoseOneParentIsMainsTip(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, mainTip := landingBranch(test)
		workTip := made.Git("rev-parse", "HEAD")
		made.Git("fetch", "--quiet", "origin", "+refs/heads/main:"+mainRemoteReference)
		made.Git("checkout", "--quiet", "-b", "merged", "main")
		made.Git("merge", "--quiet", "--no-ff", "--message", "merge work", "work")
		merge := made.Git("rev-parse", "HEAD")
		single := made.Git("commit-tree", "-p", mainTip, "-m", "one parent", merge+"^{tree}")
		queue := newLoomStandIn(test, http.StatusCreated, standInAnswer)
		opener := &queueOpener{endpoint: queue.address() + "/changes", token: standInToken, tools: *tools}
		for _, example := range []struct {
			landing string
			exit    int
			says    string
		}{
			{
				landing: merge,
				exit:    1,
				says:    "the landing " + merge + " has the parents " + mainTip + ", " + workTip,
			},
			{landing: single, exit: 0, says: "chg_0123456789abcdefghjkmnpqrs queued, position 2 in the Queue"},
		} {
			var standardOutput bytes.Buffer
			var standardError bytes.Buffer
			exit, runError := opener.runner().Run(context.Background(), steward.ToolCommand{
				Path: queueOpenerProgram,
				Arguments: []string{
					"--commit=" + example.landing, "--branch=" + standInBranch, "--title=a title", "--body=a body",
				},
				Directory:      made.Root,
				Variables:      variableEntries(submitGitVariables(nil)),
				StandardInput:  strings.NewReader(""),
				StandardOutput: &standardOutput,
				StandardError:  &standardError,
			})
			said := standardOutput.String() + standardError.String()
			if runError != nil || exit.Code != example.exit || !strings.Contains(said, example.says) {
				test.Errorf("the opener of %s exited %d (%v), want %d saying %q\n%s", example.landing, exit.Code,
					runError, example.exit, example.says, said)
			}
		}
		requests, bodies := queue.received()
		if len(requests) != 1 || !bytes.Contains(bodies[0], []byte(`"sha":"`+single+`"`)) {
			test.Errorf("the Queue was sent %d requests, want one, of %s alone\n%s", len(requests), single,
				bytes.Join(bodies, []byte("\n")))
		}
	})
}

// Submit never runs in Loom's line, one road at a time: with any variable a job, a gate unit or a builder sets, it is
// refused before it reads the Queue's variables, starting no program and posting nothing. The names are spelled here,
// so one dropped from lineVariables goes red: `LOOM_JOB_STARTED`, which the job runner sets on every job; a job's
// commit, history, kind folder and scratch; a gate unit's changed paths; a builder's `ADAMIC_BUILD_ROOT` and log, and
// a build variable no builder sets today, since every `ADAMIC_BUILD_` name is the line's. Mutants: the refusal in the
// line dropped; `LOOM_JOB_STARTED` dropped from the list.
func TestSubmitIsRefusedInLoomsLineBeforeItReadsTheQueue(test *testing.T) {
	test.Parallel()
	queue := newLoomStandIn(test, http.StatusCreated, standInAnswer)
	for _, name := range []string{
		"LOOM_JOB_STARTED",
		"LOOM_JOB_SCRATCH",
		"LOOM_JOB_REPOSITORY",
		"LOOM_JOB_COMMIT",
		"LOOM_JOB_HISTORY",
		"LOOM_KIND_FOLDER",
		"ADAMIC_GATE_CHANGED",
		"ADAMIC_BUILD_ROOT",
		"ADAMIC_BUILD_LOG",
		"ADAMIC_BUILD_A_NAME_NO_BUILDER_SETS_YET",
	} {
		ran := false
		environment, standardOutput, standardError := submitEnvironment(test.TempDir(), map[string]string{
			name:                 "set by the line",
			queueTokenVariable:   standInToken,
			queueAddressVariable: queue.address(),
		}, refusingTools(&ran))
		exitCode := runSubmit([]string{"--task", "abc123", "--title", "a title"}, environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != refusedExitCode || !strings.Contains(standardError.String(), name+" is set") || ran {
			test.Errorf("with %s set, submit exited %d having run a program %t, want %d, none, and a refusal "+
				"naming it\n%s", name, exitCode, ran, refusedExitCode, said)
		}
		if strings.Contains(said, standInToken) {
			test.Errorf("with %s set, submit said the token\n%s", name, said)
		}
	}
	if requests, _ := queue.received(); len(requests) != 0 {
		test.Errorf("submit in the line sent the Queue %d requests, want none", len(requests))
	}
}

// Submit reads its own flags, each once and well formed, passes the library's on as they came, a library flag's
// value with it even when it reads as one of submit's, and refuses --no-squash, since the Queue lands only a squash.
func TestSubmitReadsItsOwnFlagsAndPassesTheLibrarysOn(test *testing.T) {
	test.Parallel()
	opener, passed, readError := readSubmitArguments([]string{
		"--title", "--parent", "--task=abc123", "--parent=" + standInParent, "--supersedes", standInSuperseded,
		"--large", "one change", "--dry-run", "--branch", "change/mine",
	})
	wantPassed := []string{"--title", "--parent", "--task=abc123", "--dry-run", "--branch", "change/mine"}
	if readError != nil || !slices.Equal(passed, wantPassed) || opener.parent != standInParent ||
		opener.supersedes != standInSuperseded || opener.large != "one change" {
		test.Errorf("read %+v and passed %v (%v), want the three flags and %v", opener, passed, readError, wantPassed)
	}
	if !asksDryRun(passed) || asksDryRun([]string{"--title", "--dry-run"}) {
		test.Errorf("a dry run was read as asked %t of %v, and %t of a title that reads as one, want true and false",
			asksDryRun(passed), passed, asksDryRun([]string{"--title", "--dry-run"}))
	}
	for _, example := range []struct {
		arguments []string
		says      string
	}{
		{arguments: []string{"--no-squash"}, says: "--no-squash would land the branch's commits as they are"},
		{arguments: []string{"--parent", "chg_short"}, says: `--parent takes a change's id`},
		{arguments: []string{"--supersedes=main"}, says: `--supersedes takes a change's id`},
		{arguments: []string{"--large", " "}, says: "--large takes why a diff"},
		{arguments: []string{"--large", strings.Repeat("a", 501)}, says: "1 to 500 characters"},
		{arguments: []string{"--large=a", "--large=b"}, says: "--large was given twice"},
		{arguments: []string{"--parent"}, says: "--parent needs a value"},
	} {
		if _, _, readError := readSubmitArguments(example.arguments); readError == nil ||
			!strings.Contains(readError.Error(), example.says) {
			test.Errorf("%v: refused with %v, want it saying %q", example.arguments, readError, example.says)
		}
	}
}

// A submit that would post is refused, starting no program, when the Queue's token is missing or no header carries
// it, or when the address isn't one the token may be sent to; no refusal says the token.
func TestSubmitRefusesAQueueItCantSendTheTokenTo(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		token   string
		address string
		says    string
	}{
		{address: "https://queue.example.invalid", says: "LOOM_CLIENT_TOKEN is unset or empty"},
		{token: standInToken + " two", address: "https://queue.example.invalid", says: "holds a space"},
		{token: standInToken, says: "names no host"},
		{token: standInToken, address: "http://queue.example.invalid", says: "only over https"},
		{token: standInToken, address: "https://queue.example.invalid?token=x", says: "a query or a fragment"},
		{token: standInToken, address: "https://someone:else@queue.example.invalid", says: "a name and password"},
	} {
		ran := false
		variables := map[string]string{queueAddressVariable: example.address}
		if example.token != "" {
			variables[queueTokenVariable] = example.token
		}
		environment, standardOutput, standardError := submitEnvironment(test.TempDir(), variables,
			refusingTools(&ran))
		exitCode := runSubmit([]string{"--task", "abc123", "--title", "a title"}, environment)
		said := standardOutput.String() + standardError.String()
		if exitCode != refusedExitCode || ran || !strings.Contains(said, example.says) ||
			strings.Contains(said, standInToken) {
			test.Errorf("token %t and address %q: exit %d, a program run %t, want %d, none, and %q without the "+
				"token\n%s", example.token != "", example.address, exitCode, ran, refusedExitCode, example.says, said)
		}
	}
	for _, address := range []string{"https://queue.example.invalid/", "http://127.0.0.1:8080", "http://[::1]:80"} {
		if _, addressError := loomEndpointOf(queueAddressVariable, address, "/changes"); addressError != nil {
			test.Errorf("%s was refused: %v", address, addressError)
		}
	}
}

// The library's submit runs with the process's variables less the Queue's two, so no step or program it starts holds
// the token, and the process's own map is left as it was. Mutant: the library handed the process's variables whole.
func TestTheLibraryIsHandedNeitherQueueVariable(test *testing.T) {
	test.Parallel()
	environment := steward.Environment{Variables: map[string]string{
		"HOME":               "home",
		queueTokenVariable:   standInToken,
		queueAddressVariable: "https://queue.example.invalid",
	}}
	library := libraryEnvironment(environment, queueOpener{})
	if !maps.Equal(library.Variables, map[string]string{"HOME": "home"}) {
		test.Errorf("the library was handed %v, want HOME alone", library.Variables)
	}
	if environment.Variables[queueTokenVariable] != standInToken {
		test.Errorf("handing the library its variables changed the process's own: %v", environment.Variables)
	}
}

// Submit's runner hands no program it starts either Queue variable, whatever the library asked it to hand, and opens
// the opener's program in process, never asking the process's runner for it. Mutant: the runner hands a program its
// variables as the library gave them.
func TestSubmitsRunnerHandsNoProgramTheQueueVariables(test *testing.T) {
	test.Parallel()
	var found []string
	var handed [][]string
	opener := &queueOpener{tools: steward.ToolRunner{
		Find: func(name string) (string, error) {
			found = append(found, name)
			return "/stand-in/" + name, nil
		},
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			handed = append(handed, command.Variables)
			return steward.ToolExit{}, nil
		},
	}}
	runner := opener.runner()
	if program, findError := runner.Find(queueOpenerProgram); program != queueOpenerProgram || findError != nil {
		test.Errorf("the opener's program was found as %q (%v), want itself", program, findError)
	}
	program, findError := runner.Find("git")
	if findError != nil {
		test.Fatal(findError)
	}
	if _, runError := runner.Run(context.Background(), steward.ToolCommand{Path: program, Variables: []string{
		"HOME=home", queueAddressVariable + "=https://queue.example.invalid", queueTokenVariable + "=" + standInToken,
	}}); runError != nil {
		test.Fatal(runError)
	}
	if !slices.Equal(found, []string{"git"}) || len(handed) != 1 || !slices.Equal(handed[0], []string{"HOME=home"}) {
		test.Errorf("the process's runner found %v and handed %v, want git alone and HOME alone", found, handed)
	}
}

// The Queue's refusal is said in its words, its law beside them, and never with the token, which rode the request's
// Authorization header and not its address.
func TestTheQueueOpenerSaysTheQueuesRefusalAndNeverTheToken(test *testing.T) {
	test.Parallel()
	queue := newLoomStandIn(test, http.StatusUnprocessableEntity,
		`{"reason":"its history touches paths its diff doesn't","law":"HistoryOutsideDiff"}`)
	opener := &queueOpener{endpoint: queue.address() + "/changes", token: standInToken}
	_, postError := opener.post(context.Background(), queueChange{
		Commit: strings.Repeat("a", 40),
		Base:   strings.Repeat("b", 40),
		Paths:  []string{"README.md"},
	})
	want := "the Queue refused the change, HTTP 422: its history touches paths its diff doesn't (HistoryOutsideDiff)"
	if postError == nil || postError.Error() != want {
		test.Errorf("the refusal said %v, want %q", postError, want)
	}
	requests, _ := queue.received()
	if len(requests) != 1 || requests[0].Header.Get("Authorization") != "Bearer "+standInToken ||
		strings.Contains(requests[0].URL.String(), standInToken) {
		test.Errorf("the Queue was sent %d requests, want one with the token in its Authorization header alone",
			len(requests))
	}
}
