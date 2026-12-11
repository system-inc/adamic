package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/darwin"
)

// Loom's integrate kind runs verify from the facts file's commands, as cohere's integrates: judge as `verify --merge
// <sha> --task <id>`, fill as `verify --fill --task <id>` and proof as `verify --proof <sha> --task <id>` (#rn5cz2q,
// loom source/IntegrateCommands.ts). Each flag only says what the runner's variables say, the library's inputs, so the
// steps verify runs are the ones R2 runs one at a time with `verify --step <name>`, and the two roads never judge
// differently: --merge is a Land of the merge, --proof a Proof of the test merge, and --fill a Fill of the base itself,
// with the base as its candidate, so the change is empty and every step skips as it does today. A flag and a variable
// that say different things are refused before the run, as the library refuses an argument it doesn't take: exit 2,
// words on standard error, and no report.

// verifyWord is the word that runs verify on the command line.
const verifyWord = "verify"

// The integrate flags' names, spelled without their dashes.
const (
	mergeFlagName = "merge"
	proofFlagName = "proof"
	fillFlagName  = "fill"
	taskFlagName  = "task"
)

// integrateFlags are verify's flags for Loom's integrate kind.
var integrateFlags = []steward.Flag{
	{
		Name:       mergeFlagName,
		TakesValue: true,
		Help:       "judge Loom's merge of the candidate onto main, its whole sha, as a Land",
	},
	{
		Name:       proofFlagName,
		TakesValue: true,
		Help:       "judge a pull request's test merge, its whole sha, as a Proof, landing nothing",
	},
	{Name: fillFlagName, Help: "judge main's tip itself, STEWARD_BASE, as a Fill: an empty change every step skips"},
	{Name: taskFlagName, TakesValue: true, Help: "the task the integration finishes, as STEWARD_TASK says it"},
}

// verifyValuedFlags are the other flags verify takes with a value, the library's and the project's, whose value
// integrateVariables passes over unread.
var verifyValuedFlags = []string{"report", "step", darwin.RecordsFlag.Name}

// integrateVariables are variables with what the integrate flags among arguments say laid over them:
// `STEWARD_EVENT` and `STEWARD_CANDIDATE` for --merge, --proof or --fill, and `STEWARD_TASK` for --task. Arguments
// that don't run verify, or ask for its help, hand variables back as they are. A flag that a variable already set
// contradicts, two of --merge, --proof and --fill, a sha that isn't one and a --fill with no `STEWARD_BASE` are
// refused. A flag given twice, or with no value, is left for the library to refuse.
func integrateVariables(arguments []string, variables map[string]string) (map[string]string, error) {
	if len(arguments) == 0 || arguments[0] != verifyWord || slices.Contains(arguments, "--help") {
		return variables, nil
	}
	given := map[string]string{}
	for index := 1; index < len(arguments); index++ {
		name, value, isJoined := strings.Cut(strings.TrimPrefix(arguments[index], "--"), "=")
		switch {
		case !strings.HasPrefix(arguments[index], "--"):
		case name == fillFlagName:
			given[name] = ""
		case name == mergeFlagName || name == proofFlagName || name == taskFlagName:
			if !isJoined {
				if index+1 >= len(arguments) {
					continue
				}
				index++
				value = arguments[index]
			}
			if _, twice := given[name]; !twice {
				given[name] = value
			}
		case slices.Contains(verifyValuedFlags, name) && !isJoined:
			index++
		}
	}
	laid := maps.Clone(variables)
	if laid == nil {
		laid = map[string]string{}
	}
	modes := []string{}
	for _, name := range []string{mergeFlagName, proofFlagName, fillFlagName} {
		if _, isGiven := given[name]; isGiven {
			modes = append(modes, "--"+name)
		}
	}
	if len(modes) > 1 {
		return nil, fmt.Errorf("%s were given together, and verify judges one run: a merge, a proof or a fill",
			strings.Join(modes, " and "))
	}
	var event report.RunEvent
	var candidate string
	switch {
	case len(modes) == 0:
	case modes[0] == "--"+fillFlagName:
		base, hasBase := laid[steward.VariableBase]
		if !hasBase {
			return nil, fmt.Errorf("--fill judges main's tip, which %s names, and it is unset", steward.VariableBase)
		}
		event, candidate = report.RunEventFill, base
	default:
		name := strings.TrimPrefix(modes[0], "--")
		candidate = given[name]
		if !isFullCommitName(candidate) {
			return nil, fmt.Errorf("--%s is %q, and a commit is 40 lowercase hex digits", name, candidate)
		}
		event = report.RunEventLand
		if name == proofFlagName {
			event = report.RunEventProof
		}
	}
	if event != "" {
		if refusal := contradicted(laid, steward.VariableEvent, string(event), modes[0]); refusal != nil {
			return nil, refusal
		}
		if refusal := contradicted(laid, steward.VariableCandidate, candidate, modes[0]); refusal != nil {
			return nil, refusal
		}
		laid[steward.VariableEvent] = string(event)
		laid[steward.VariableCandidate] = candidate
	}
	if task, isGiven := given[taskFlagName]; isGiven {
		task = strings.TrimPrefix(strings.TrimSpace(task), "#")
		if task == "" {
			return nil, errors.New("--task names no task")
		}
		// The runner's task is read as --task is, so `#abc` and `abc` name one task.
		if held, isSet := laid[steward.VariableTask]; isSet {
			laid[steward.VariableTask] = strings.TrimPrefix(strings.TrimSpace(held), "#")
		}
		if refusal := contradicted(laid, steward.VariableTask, task, "--task"); refusal != nil {
			return nil, refusal
		}
		laid[steward.VariableTask] = task
	}
	return laid, nil
}

// contradicted refuses value, which flag gives name, when variables set name already to another value: the flag and
// the variable name one fact and say different things. It is nil otherwise.
func contradicted(variables map[string]string, name string, value string, flag string) error {
	if held, isSet := variables[name]; isSet && held != value {
		return fmt.Errorf("%s is %q and %s says %q: they name one fact and say different things, so verify refuses "+
			"rather than pick one", name, held, flag, value)
	}
	return nil
}
