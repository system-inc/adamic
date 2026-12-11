package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/records"
)

// proveCommand asks Loom's Jobs on Zach for a proof job at a commit, as a mind proves a change without ahra (Adamic
// Loom's ruling on #kedzkx5): the job runs a script the commit tracks, behind steward's fixed sealed opening
// (proveOpening), so every line it runs is in the commit. The commit goes to GitHub first, pushed, never forced, to a
// branch of its own, proof/<task>-<its first 12 digits>, since the node road fetches a job's commit from GitHub alone;
// and before that push it is held to the public push hook's rules (records.List), since adamic is public. Then the ask
// is posted with the mind's own token as its bearer and `X-Loom-Mind` naming the mind the token is bound to, and the
// job's id and place in line are said. Like submit it is refused in Loom's line before it reads any Loom variable, and
// no process it starts holds one.
const proveCommand = "prove"

// proveUsage is the command line prove takes.
const proveUsage = "prove --task <id> --title <what it proves> --script <path> [--at <commit>] [--size H8|F16|F64] " +
	"[--ceiling <45m>] [--keep <path>] [--dry-run]"

// proveOpening is the fixed opening of every command prove asks for, the sealed form every adamic proof runs in, and
// the script follows it as `bash <script>`.
const proveOpening = "source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && " +
	"sandboxed_repositories"

// proveRepository is the repository a proof job runs at, by the name Loom knows it by.
const proveRepository = "adamic"

// proveBranchPrefix opens the branch on origin a proof's commit is pushed to.
const proveBranchPrefix = "proof/"

// jobSizes are the sizes a job's machine may be asked for, the least it holds (ahra's LoomJobSizeNeeds).
var jobSizes = []string{"H8", "F16", "F64"}

// proveTaskPattern is a task's id as an ask names it, and provePathPattern a path prove takes for the script or the
// kept file: relative, its parts plain letters, digits, dots, dashes and underscores, so the command holds it as it is
// with no quoting to get wrong.
var (
	proveTaskPattern = regexp.MustCompile(`^[0-9a-z]{2,16}$`)
	provePathPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*(/[A-Za-z0-9_][A-Za-z0-9._-]*)*$`)
	mindPattern      = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// The bounds of a job's title, as Zach takes one (ahra's LoomJobTitle).
const (
	jobTitleFewestCharacters = 3
	jobTitleMostCharacters   = 120
)

// zachUnanswered is what prove says when Zach gives no answer: an ask has no key Zach could tell a second from the
// first by, so the job may be queued all the same.
const zachUnanswered = "Zach gave no answer; look before asking again"

// runProve is the prove command. It answers 0 once Zach queued the job, or took a dry run's ask; refusedExitCode for
// a command line, a place or a commit it won't ask from, before anything is pushed or asked; and 1 when a push fails,
// or Zach refuses the job or gives no answer.
func runProve(arguments []string, environment steward.Environment) int {
	say := func(code int, problem string) int {
		refused := ""
		if code == refusedExitCode {
			refused = "refused: "
		}
		// Ignored: the exit code already reports it, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward %s: %s%s\n", proveCommand, refused, problem)
		return code
	}
	if name := lineVariableOf(environment.Variables); name != "" {
		return say(refusedExitCode, name+" is set, so this runs in Loom's line, a job's or a builder's, and prove "+
			"is a mind's tool on the mind's own machine: it never runs in the line, and reads no Loom token there")
	}
	asked, argumentsError := readProveArguments(arguments)
	if argumentsError != nil {
		return say(refusedExitCode, argumentsError.Error()+"; it takes "+proveUsage)
	}
	endpoint, token, mind, accessError := readJobsAccess(environment.Variables)
	if accessError != nil {
		return say(refusedExitCode, accessError.Error())
	}
	cancel := context.Background()
	root := environment.WorkingDirectory
	variables := []string{}
	for _, name := range slices.Sorted(maps.Keys(environment.Variables)) {
		variables = append(variables, name+"="+environment.Variables[name])
	}
	git := func(input string, gitArguments ...string) (string, error) {
		return runGit(cancel, environment.Tools, root, variables, input, gitArguments...)
	}
	ask, commitProblem := proveCommit(cancel, environment, git, variables, asked)
	if commitProblem != nil {
		return say(refusedExitCode, commitProblem.Error())
	}
	branch := proveBranchPrefix + ask.Task + "-" + ask.At.Commit[:12]
	held, heldError := originBranch(git, branch)
	switch {
	case heldError != nil:
		return say(refusedExitCode, heldError.Error())
	case held != "" && held != ask.At.Commit:
		return say(refusedExitCode, fmt.Sprintf("origin's %s is at %s, not %s, and prove never moves a branch",
			branch, held, ask.At.Commit))
	case held == "" && asked.isDryRun:
		// Ignored: a dry run's note to the person reading, which nothing reads back.
		fmt.Fprintf(environment.StandardError, "prove: a dry run, so nothing is pushed: it would push %s to origin's "+
			"%s\n", ask.At.Commit[:12], branch)
	case held == "":
		if _, pushError := git("", "push", "origin", ask.At.Commit+":refs/heads/"+branch); pushError != nil {
			return say(1, "pushing "+ask.At.Commit[:12]+" to origin's "+branch+" failed: "+pushError.Error())
		}
		pushed, pushedError := originBranch(git, branch)
		if pushedError != nil || pushed != ask.At.Commit {
			return say(1, fmt.Sprintf("origin's %s doesn't hold %s once pushed (%v), so nothing was asked", branch,
				ask.At.Commit, pushedError))
		}
		// Ignored: as above.
		fmt.Fprintf(environment.StandardError, "prove: pushed %s to origin's %s\n", ask.At.Commit[:12], branch)
	}
	said, askProblem := askJobs(cancel, endpoint, token, mind, ask, asked.isDryRun)
	if askProblem != "" {
		return say(1, askProblem)
	}
	// Ignored: the job is asked, and its line is the answer; a write that fails leaves it to Loom's board.
	fmt.Fprintln(environment.StandardOutput, said)
	return 0
}

// readJobsAccess reads Jobs' address, the mind's token and the mind it is bound to from the process's variables, the
// one place prove reads any of them, refusing an address the token may not go to, a token no header carries, and a
// mind that is missing or no mind's name. It answers Jobs' `/jobs` endpoint, the token and the mind.
func readJobsAccess(variables map[string]string) (string, string, string, error) {
	endpoint, addressError := loomEndpointOf(jobsAddressVariable, variables[jobsAddressVariable], "/jobs")
	if addressError != nil {
		return "", "", "", addressError
	}
	if tokenError := checkQueueToken(variables[queueTokenVariable]); tokenError != nil {
		return "", "", "", tokenError
	}
	if !mindPattern.MatchString(variables[mindVariable]) {
		return "", "", "", fmt.Errorf("%s names the mind the token is bound to, and it is %q, no mind's name",
			mindVariable, variables[mindVariable])
	}
	return endpoint, variables[queueTokenVariable], variables[mindVariable], nil
}

// readProveArguments reads prove's flags, each as `--name value` or `--name=value` and each at most once.
func readProveArguments(arguments []string) (proveArguments, error) {
	asked := proveArguments{ask: jobAsk{Kind: "proof", AtOnGitHub: true}, at: "HEAD"}
	given := map[string]bool{}
	for index := 0; index < len(arguments); index++ {
		name, value, isJoined := strings.Cut(arguments[index], "=")
		if name == "--dry-run" && !isJoined {
			asked.isDryRun = true
			continue
		}
		if !slices.Contains([]string{"--task", "--title", "--script", "--at", "--size", "--ceiling", "--keep"}, name) {
			return proveArguments{}, fmt.Errorf("%q is none of its flags", arguments[index])
		}
		if given[name] {
			return proveArguments{}, fmt.Errorf("%s was given twice", name)
		}
		given[name] = true
		if !isJoined {
			if index+1 == len(arguments) {
				return proveArguments{}, fmt.Errorf("%s needs a value", name)
			}
			index++
			value = arguments[index]
		}
		if valueError := readProveFlag(&asked, name, value); valueError != nil {
			return proveArguments{}, valueError
		}
	}
	switch {
	case asked.ask.Task == "" || asked.ask.Title == "" || asked.script == "":
		return proveArguments{}, errors.New("--task, --title and --script are each needed")
	case asked.at == "":
		return proveArguments{}, errors.New("--at names no commit")
	}
	return asked, nil
}

// readProveFlag reads one flag's value into asked, refusing one out of form.
//
// Mutates: asked the arguments being read, which this fills in one flag at a time.
func readProveFlag(asked *proveArguments, name string, value string) error {
	switch name {
	case "--task":
		if !proveTaskPattern.MatchString(value) {
			return fmt.Errorf("--task takes a task's id, lowercase letters and digits, and %q is none", value)
		}
		asked.ask.Task = value
	case "--title":
		count := utf8.RuneCountInString(value)
		if count < jobTitleFewestCharacters || count > jobTitleMostCharacters || strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("--title says what the job proves on one line of %d to %d characters",
				jobTitleFewestCharacters, jobTitleMostCharacters)
		}
		asked.ask.Title = value
	case "--script", "--keep":
		if !provePathPattern.MatchString(value) || slices.Contains(strings.Split(value, "/"), "..") {
			return fmt.Errorf("%s takes a path relative to the tree's root, its parts letters, digits, dots, dashes "+
				"and underscores, and %q is none", name, value)
		}
		if name == "--script" {
			asked.script = value
			return nil
		}
		asked.ask.Keep = value
	case "--at":
		asked.at = value
	case "--size":
		if !slices.Contains(jobSizes, value) {
			return fmt.Errorf("--size takes one of %s, and %q is none", strings.Join(jobSizes, ", "), value)
		}
		asked.ask.Size = value
	case "--ceiling":
		ceiling, parseError := time.ParseDuration(value)
		if parseError != nil || ceiling < time.Second {
			return fmt.Errorf("--ceiling takes a length such as 45m or 1h, and %q is none", value)
		}
		asked.ask.CeilingSeconds = int64(ceiling / time.Second)
	}
	return nil
}

// proveCommit is asked's job at the commit asked.at names: the script read at that commit, a tracked regular file,
// parsed by bash with -n, and the commit held to the public push hook's rules against origin's main as fetched now,
// each path it refuses named. It answers the job with its commit and command, or why it won't ask from that commit.
// records.List runs its git outside the tool runner, under toolchain's git environment, which hands git none of the
// process's variables but its path and temporary directory, so no Loom variable reaches it either.
func proveCommit(
	cancel context.Context,
	environment steward.Environment,
	git func(input string, arguments ...string) (string, error),
	variables []string,
	asked proveArguments,
) (jobAsk, error) {
	ask := asked.ask
	resolved, resolveError := git("", "rev-parse", "--verify", "--quiet", "--end-of-options", asked.at+"^{commit}")
	if resolveError != nil {
		return jobAsk{}, fmt.Errorf("%q is no commit this repository holds: %w", asked.at, resolveError)
	}
	ask.At = jobCommit{Repository: proveRepository, Commit: strings.TrimSpace(resolved)}
	listed, listError := git("", "ls-tree", "-z", ask.At.Commit, "--", asked.script)
	if listError != nil {
		return jobAsk{}, listError
	}
	header, listedPath, _ := strings.Cut(strings.TrimSuffix(listed, "\x00"), "\t")
	fields := strings.Fields(header)
	if listedPath != asked.script || len(fields) != 3 || fields[1] != "blob" ||
		(fields[0] != "100644" && fields[0] != "100755") {
		return jobAsk{}, fmt.Errorf("%s is no tracked file at %s, and a proof runs only a script its commit holds",
			asked.script, ask.At.Commit[:12])
	}
	script, readError := git("", "cat-file", "blob", fields[2])
	if readError != nil {
		return jobAsk{}, readError
	}
	_, said, code, bashError := runProgram(cancel, environment.Tools, "bash", environment.WorkingDirectory, variables,
		script, "-n")
	if bashError != nil {
		return jobAsk{}, bashError
	}
	if code != 0 {
		return jobAsk{}, fmt.Errorf("bash -n refuses %s at %s: %s", asked.script, ask.At.Commit[:12],
			strings.TrimSpace(said))
	}
	ask.Command = proveOpening + " && bash " + asked.script
	if _, fetchError := git("", "fetch", "--no-recurse-submodules", "origin",
		"+refs/heads/main:"+mainRemoteReference); fetchError != nil {
		return jobAsk{}, fmt.Errorf("fetching origin's main to hold the commit to the push hook's rules: %w",
			fetchError)
	}
	listing, listingError := records.List(environment.WorkingDirectory, mainRemoteReference, ask.At.Commit)
	if listingError != nil {
		return jobAsk{}, listingError
	}
	refused := []string{}
	for _, entry := range listing.Entries {
		if entry.HookRefusal != "" {
			refused = append(refused, entry.Path+" ("+entry.HookRefusal+")")
		}
	}
	if len(refused) > 0 {
		return jobAsk{}, fmt.Errorf("%s holds what the public push hook refuses, and adamic is public, so nothing "+
			"was pushed or asked: %s", ask.At.Commit[:12], strings.Join(refused, ", "))
	}
	return ask, nil
}

// originBranch is the commit origin's branch holds, read now, or empty when origin has no such branch.
func originBranch(git func(input string, arguments ...string) (string, error), branch string) (string, error) {
	held, readError := git("", "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if readError != nil {
		return "", fmt.Errorf("reading whether origin has %s: %w", branch, readError)
	}
	if fields := strings.Fields(held); len(fields) > 0 {
		return fields[0], nil
	}
	return "", nil
}

// askJobs posts ask to Jobs at endpoint as mind, with the token as the bearer, and answers the line said of Zach's
// answer, the job's id and place once queued or a dry run's row, or else what went wrong: Zach's refusal in its
// words, or, for a 5xx or no answer at all, zachUnanswered, since the job may be queued all the same.
func askJobs(
	cancel context.Context,
	endpoint string,
	token string,
	mind string,
	ask jobAsk,
	isDryRun bool,
) (said string, problem string) {
	// The command's `&&` sent as written rather than as \u0026, so the body reads as the command a person wrote.
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if encodeError := encoder.Encode(ask); encodeError != nil {
		return "", "encoding the ask: " + encodeError.Error()
	}
	body := bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))
	address := endpoint
	if isDryRun {
		address += "?dry=1"
	}
	status, _, read, askError := askLoom(cancel, http.MethodPost, address, token, mind, body)
	switch {
	case askError != nil:
		return "", zachUnanswered + ": " + askError.Error()
	case status >= http.StatusInternalServerError:
		return "", fmt.Sprintf("%s: HTTP %d", zachUnanswered, status)
	case isDryRun && status == http.StatusOK:
		return "a dry run, so nothing is queued: Zach would queue " + strings.Join(strings.Fields(string(read)), " "),
			""
	case status != http.StatusAccepted:
		return "", fmt.Sprintf("Zach refused the job, HTTP %d: %s", status, queueSaid(read))
	}
	var answer jobAnswer
	if decodeError := json.Unmarshal(read, &answer); decodeError != nil || answer.Identifier == "" {
		return "", "Zach took the job, HTTP 202, and its answer names none: look before asking again"
	}
	if answer.Place == nil {
		return answer.Identifier + " " + strings.ToLower(answer.State), ""
	}
	return fmt.Sprintf("%s %s, position %d, %d ahead", answer.Identifier, strings.ToLower(answer.State),
		answer.Place.Position, answer.Place.Ahead), ""
}
