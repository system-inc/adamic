package main

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/system-inc/steward-go/source/steward"
	"github.com/system-inc/steward-go/source/submit"
)

// submitCommand lands a mind's branch through Loom's Queue as one change: the library's squash submit (steward-go
// source/submit) cuts one commit of the branch's tree onto main's tip, the landing, runs the library's preflight kit
// on it, keeps the branch on origin under keptBranchPrefix and pushes the landing to its own branch, then posts the
// landing to the Queue's `POST /changes` as the mind itself (queueOpener), printing the change's id and its place in
// line as the Queue answers. The Queue reads a change's facts from GitHub, so both branches are pushed first; a
// branch's many commits land as one, so the Queue's HistoryOutsideDiff never reads history the diff doesn't touch.
//
// It is a mind's tool on the mind's own machine (Adamic Loom's ruling on #x4brx1h): in a Loom job or on a builder it
// is refused before it reads the Queue's variables (lineVariables). Everyone else lands by pull request.
const submitCommand = "submit"

// The two variables a mind's submit reads the Queue from, and the only place either is read: the mind's own Loom
// client token, the one ahra presents for the mind today, and the Queue's address. Never a file steward finds and
// never a token steward mints. The token rides the Authorization header alone, never an address or a message, and
// neither variable reaches any process submit starts (withoutLoomVariables).
const (
	queueTokenVariable   = "LOOM_CLIENT_TOKEN"
	queueAddressVariable = "LOOM_QUEUE_URL"
)

// The two further variables prove reads beside the token (prove.go): the address of Loom's Jobs on Zach, and the mind
// the token is bound to, which Jobs reads from the ask's `X-Loom-Mind` header. Neither reaches any process steward
// starts either.
const (
	jobsAddressVariable = "LOOM_JOBS_URL"
	mindVariable        = "LOOM_MIND"
)

// lineVariables are the variables Loom's runners set and a mind's shell never does, so one set means submit runs in
// the line (Adamic Loom's ruling on #x4brx1h). `LOOM_JOB_STARTED` is the job runner's own word, set last by root on
// every job of every node box and rented machine, Linux and Mac (loom-node job_wrapper/supervise.go and
// unit_linux.go, its README's job environment); the other job variables name a job's commit, history, kind folder and
// scratch where a runner hands them, and go/setup/sandboxed-job.sh reads them; `ADAMIC_GATE_CHANGED` is the changed
// paths a gate unit's launch sets. A builder is held by lineVariablePrefixes. A keeper's hand job (`loom control
// keep`, the road retiring under #2mmrc61) sets none of these, and is held by what no keeper hands it: without a
// token and the Queue's address submit is refused before any git runs.
var lineVariables = []string{
	"LOOM_JOB_STARTED",
	"LOOM_JOB_SCRATCH",
	"LOOM_JOB_REPOSITORY",
	"LOOM_JOB_COMMIT",
	"LOOM_JOB_HISTORY",
	"LOOM_KIND_FOLDER",
	"ADAMIC_GATE_CHANGED",
}

// lineVariablePrefixes open the names of variables only Loom's line sets, any one of which means submit runs there:
// every `ADAMIC_BUILD_` variable, the build root, log, cache and store a builder and a key check set (adamic-loom
// builder/builder.go, builder/tree.go, runner/keycheck.go), and any such name the builders set from here on.
var lineVariablePrefixes = []string{"ADAMIC_BUILD_"}

// lineVariableOf is the first variable of variables that says submit runs in Loom's line, lineVariables in their
// order and then the names lineVariablePrefixes open, sorted, or empty when none does.
func lineVariableOf(variables map[string]string) string {
	for _, name := range lineVariables {
		if _, isSet := variables[name]; isSet {
			return name
		}
	}
	for _, name := range slices.Sorted(maps.Keys(variables)) {
		if slices.ContainsFunc(lineVariablePrefixes, func(prefix string) bool {
			return strings.HasPrefix(name, prefix)
		}) {
			return name
		}
	}
	return ""
}

// mainRemoteReference is the reference submit fetches origin's main into, the landing's one parent and the base the
// Queue is told.
const mainRemoteReference = "refs/remotes/origin/main"

// keptBranchPrefix opens the branch on origin a landing keeps the mind's branch on, as it was, for the record of its
// commits.
const keptBranchPrefix = "kept/"

// queueOpenerProgram is the name the declaration's opener runs under. The library hands an opener to the tool runner
// it was given, and submit's runner (queueOpener.runner) opens it in steward's own process rather than starting one,
// since the token never reaches a child. exec.LookPath answers only a path holding a slash, so a name with none never
// names a real program. The library says it as the one the landing is handed to.
const queueOpenerProgram = "Loom's Queue"

// submitDeclaration is Adamic's submit as the library declares one: every submit a squash onto main's tip as the
// fetch leaves it, origin's main alone fetched, since the Queue lands what a mind submits, and the landing opened by
// the Queue's opener in place of a pull request. A pull request takes GitHub's merge queue instead, judged by Loom's
// integrate job. No rule of subjects is declared, so the preflight says it left them unchecked; a landing's subject is
// its title.
var submitDeclaration = submit.Declaration{
	Base:             "main",
	BranchPrefix:     "change/",
	Squash:           true,
	KeptBranchPrefix: keptBranchPrefix,
	Opener:           &submit.Opener{Program: queueOpenerProgram},
	Fetch: &submit.Fetch{
		Refspecs: []string{"+refs/heads/main:" + mainRemoteReference},
		BaseRef:  mainRemoteReference,
	},
}

// changeIdentifier is a change's id in the Queue, as its door holds one (loom source/Changes.ts ChangeIdPattern):
// `chg_` and 26 lowercase base32 characters without i, l, o or u.
var changeIdentifier = regexp.MustCompile(`^chg_[0-9a-hjkmnp-tv-z]{26}$`)

// largeMostCharacters is the most characters the Queue takes of why a large change is one change.
const largeMostCharacters = 500

// libraryValuedFlags are the library's flags that take a value, whose value submit passes on with them unread.
var libraryValuedFlags = []string{"--task", "--title", "--branch"}

// submitUsage is the command line submit takes, said when one doesn't read.
const submitUsage = "submit --task <id> --title <title> [--branch <name>] [--parent <change>] " +
	"[--supersedes <change>] [--large <why it is one change>] [--dry-run]"

// runSubmit is the submit command: refused in the line, its own flags read and the rest handed to the library's
// submit with the Queue's opener, which the library runs once every check passed and the landing is pushed. It
// answers the library's exit code: 0 once the Queue took the change, or a dry run's checks passed; 1 for a refusal, a
// check that failed or a Queue that refused; 2 for a command line, or a place, it can't run with.
func runSubmit(arguments []string, environment steward.Environment) int {
	refuse := func(problem string) int {
		// Ignored: the exit code already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward %s: refused: %s\n", submitCommand, problem)
		return refusedExitCode
	}
	if name := lineVariableOf(environment.Variables); name != "" {
		return refuse(name + " is set, so this runs in Loom's line, a job's or a builder's, and submit is a " +
			"mind's tool on the mind's own machine: it never runs in the line, and reads no Queue token there")
	}
	opener, passed, argumentsError := readSubmitArguments(arguments)
	if argumentsError != nil {
		return refuse(argumentsError.Error() + "; it takes " + submitUsage)
	}
	// A dry run pushes and posts nothing, so it reads neither variable and a mind runs one with no token at all.
	if !asksDryRun(passed) {
		queueError := opener.readQueue(environment.Variables)
		if queueError != nil {
			return refuse(queueError.Error())
		}
	}
	return submit.Command(passed, submitDeclaration, libraryEnvironment(environment, opener))
}

// libraryEnvironment is the environment the library's submit runs in: the process's, its variables without the
// Queue's, and its tools submit's runner, which opens the landing in process and hands no child either variable.
func libraryEnvironment(environment steward.Environment, opener queueOpener) steward.Environment {
	library := environment
	library.Variables = maps.Clone(environment.Variables)
	maps.DeleteFunc(library.Variables, func(name string, _ string) bool {
		return isLoomVariable(name)
	})
	opener.tools = environment.Tools
	library.Tools = opener.runner()
	return library
}

// isLoomVariable says whether name is one of the variables steward reads Loom from: the token, the Queue's and Jobs'
// addresses, and the mind the token is bound to.
func isLoomVariable(name string) bool {
	return name == queueTokenVariable || name == queueAddressVariable || name == jobsAddressVariable ||
		name == mindVariable
}

// withoutLoomVariables is a program's variables, each `NAME=value`, with Loom's taken out (isLoomVariable), so no
// process steward starts, its own checks' and the library's among them, ever holds the token.
func withoutLoomVariables(variables []string) []string {
	return slices.DeleteFunc(slices.Clone(variables), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return isLoomVariable(name)
	})
}

// readSubmitArguments reads submit's own flags into the opener, each as `--name value` or `--name=value` and each at
// most once: --parent and --supersedes, a change's id each, and --large, why a large change is one change. The rest
// is passed on to the library as it came, a library flag's value with it unread; --no-squash is refused, since the
// Queue lands only a squash with main's tip as its one parent.
func readSubmitArguments(arguments []string) (queueOpener, []string, error) {
	opener := queueOpener{}
	passed := []string{}
	given := map[string]bool{}
	for index := 0; index < len(arguments); index++ {
		name, value, isJoined := strings.Cut(arguments[index], "=")
		switch {
		case name == "--no-squash":
			return queueOpener{}, nil, errors.New("--no-squash would land the branch's commits as they are, and the " +
				"Queue lands a branch only as one commit with main's tip as its one parent")
		case slices.Contains(libraryValuedFlags, name):
			passed = append(passed, arguments[index])
			if !isJoined && index+1 < len(arguments) {
				index++
				passed = append(passed, arguments[index])
			}
			continue
		case name != "--parent" && name != "--supersedes" && name != "--large":
			passed = append(passed, arguments[index])
			continue
		}
		if given[name] {
			return queueOpener{}, nil, fmt.Errorf("%s was given twice", name)
		}
		given[name] = true
		if !isJoined {
			if index+1 == len(arguments) {
				return queueOpener{}, nil, fmt.Errorf("%s needs a value", name)
			}
			index++
			value = arguments[index]
		}
		switch name {
		case "--parent", "--supersedes":
			if !changeIdentifier.MatchString(value) {
				return queueOpener{}, nil, fmt.Errorf(
					"%s takes a change's id, chg_ and 26 lowercase base32 characters, and %q is none",
					name,
					value,
				)
			}
			if name == "--parent" {
				opener.parent = value
				continue
			}
			opener.supersedes = value
		case "--large":
			if strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > largeMostCharacters {
				return queueOpener{}, nil, fmt.Errorf(
					"--large takes why a diff past the Queue's size bound is still one change, 1 to %d characters",
					largeMostCharacters,
				)
			}
			opener.large = value
		}
	}
	return opener, passed, nil
}

// asksDryRun says whether the arguments the library is handed ask it for a dry run, a library flag's value read as
// that value and never as a flag, as the library reads it.
func asksDryRun(passed []string) bool {
	for index := 0; index < len(passed); index++ {
		switch {
		case passed[index] == "--dry-run":
			return true
		case slices.Contains(libraryValuedFlags, passed[index]):
			index++
		}
	}
	return false
}

// loomEndpointOf is route at the Loom service address names, as variable holds it: https, or http to this machine's
// own loopback alone, since the token rides every request; with no name and password, query or fragment, each of
// which would carry what the token's header carries or change where it goes.
func loomEndpointOf(variable string, address string, route string) (string, error) {
	parsed, parseError := url.Parse(address)
	if parseError != nil {
		return "", fmt.Errorf("%s doesn't read as an address: %w", variable, parseError)
	}
	isLoopback := parsed.Hostname() == "localhost"
	if internetProtocol := net.ParseIP(parsed.Hostname()); internetProtocol != nil {
		isLoopback = internetProtocol.IsLoopback()
	}
	switch {
	case parsed.Host == "":
		return "", fmt.Errorf("%s is %q, which names no host", variable, address)
	case parsed.Scheme != "https" && (parsed.Scheme != "http" || !isLoopback):
		return "", fmt.Errorf(
			"%s is %q, and the token is sent only over https, or over http to this machine's own loopback",
			variable,
			address,
		)
	case parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "":
		return "", fmt.Errorf(
			"%s names a name and password, a query or a fragment, and a Loom service's address holds none",
			variable,
		)
	}
	return strings.TrimSuffix(parsed.String(), "/") + route, nil
}

// checkQueueToken refuses a token no Authorization header can carry as it is, never saying the token itself.
func checkQueueToken(token string) error {
	if token == "" {
		return fmt.Errorf("%s is unset or empty, and a mind submits with its own Loom client token", queueTokenVariable)
	}
	if strings.ContainsFunc(token, func(character rune) bool {
		return unicode.IsSpace(character) || unicode.IsControl(character) || character > unicode.MaxASCII
	}) {
		return fmt.Errorf("%s holds a space, a control character or a character past ASCII, which no token does",
			queueTokenVariable)
	}
	return nil
}
