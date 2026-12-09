package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/steward"
)

// queueRequestBound is how long the Queue's answer to a change is waited for. The Queue asks GitHub for the change's
// facts before it answers, which takes seconds.
const queueRequestBound = 2 * time.Minute

// queueAnswerMostBytes is the most of the Queue's answer read, an answer being a line of JSON.
const queueAnswerMostBytes = 1 << 20

// gitOutputBound is how long the opener waits, once a git it ran has exited, for its output to end, as the library's
// session waits (steward.DefaultHeldOutputBound).
const gitOutputBound = steward.DefaultHeldOutputBound

// queueOpener opens a landing in Loom's Queue as the mind itself: the library's submit hands it the landing it pushed
// (--commit), and it posts the change to the Queue's `POST /changes` with the mind's own token, from steward's own
// process. It is also the tool runner the library runs every other program through, which hands none of them the
// Queue's variables.
type queueOpener struct {
	// endpoint is the Queue's `/changes`, read from its address (queueAddressOf); empty on a dry run.
	endpoint string
	// token is the mind's own Loom client token, which rides the Authorization header and nothing else.
	token string
	// parent is the change in line this one stacks on, empty for none.
	parent string
	// supersedes is the change of the same owner this one replaces, which the Queue withdraws as this one joins.
	supersedes string
	// large is why a diff past the Queue's size bound is still one change, empty for none.
	large string
	// tools are the process's, which start every program submit runs.
	tools steward.ToolRunner
}

// readQueue reads the Queue's address and the mind's token from the process's variables, the one place either is
// read, refusing an address the token may not go to and a token no header carries.
func (opener *queueOpener) readQueue(variables map[string]string) error {
	endpoint, addressError := queueAddressOf(variables[queueAddressVariable])
	if addressError != nil {
		return addressError
	}
	if tokenError := checkQueueToken(variables[queueTokenVariable]); tokenError != nil {
		return tokenError
	}
	opener.endpoint = endpoint
	opener.token = variables[queueTokenVariable]
	return nil
}

// runner is the tool runner the library's submit runs with: the opener's program opens the landing in this process,
// and every other runs through the process's runner with the Queue's variables taken out of its own. Its zero tools
// run nothing, as the library's zero runner runs nothing.
func (opener *queueOpener) runner() steward.ToolRunner {
	return steward.ToolRunner{
		Find: func(name string) (string, error) {
			if name == queueOpenerProgram {
				return queueOpenerProgram, nil
			}
			if opener.tools.Find == nil {
				return "", errors.New("submit was handed no way to find outside programs")
			}
			return opener.tools.Find(name)
		},
		Run: func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			if command.Path == queueOpenerProgram {
				return opener.open(cancel, command), nil
			}
			if opener.tools.Run == nil {
				return steward.ToolExit{Code: -1}, errors.New("submit was handed no way to run outside programs")
			}
			command.Variables = withoutQueueVariables(command.Variables)
			return opener.tools.Run(cancel, command)
		},
	}
}

// open is the opener's program: it reads the landing from --commit, holds it to the Queue's door, its one parent
// main's tip as fetched, posts it with the paths it changes against that tip, and says the change's id and its place
// in line as its last line, which the library says as its own. Every refusal is said on standard error, exit 1, and
// the library then says the landing didn't open.
func (opener *queueOpener) open(cancel context.Context, command steward.ToolCommand) steward.ToolExit {
	said, openError := opener.openLanding(cancel, command)
	if openError != nil {
		// Ignored: the exit code already reports it, and the library reads this as the opener's words.
		fmt.Fprintln(command.StandardError, openError.Error())
		return steward.ToolExit{Code: 1}
	}
	// Ignored: as above; a line the library can't read is said by it as an opener that named no change.
	fmt.Fprintln(command.StandardOutput, said)
	return steward.ToolExit{Code: 0}
}

// openLanding is open's work, answering the line it says.
func (opener *queueOpener) openLanding(cancel context.Context, command steward.ToolCommand) (string, error) {
	if opener.endpoint == "" {
		return "", errors.New("the Queue's address was never read, so nothing was posted")
	}
	landing := ""
	for _, argument := range command.Arguments {
		if value, isCommit := strings.CutPrefix(argument, "--commit="); isCommit {
			landing = value
		}
	}
	if !isFullCommitName(landing) {
		return "", errors.New("the library handed no landing commit as --commit=<40 hex digits>, so nothing was posted")
	}
	mainTip, tipError := opener.git(cancel, command, "rev-parse", "--verify", "--quiet",
		mainRemoteReference+"^{commit}")
	if tipError != nil {
		return "", fmt.Errorf("reading main's tip as fetched: %w", tipError)
	}
	mainTip = strings.TrimSpace(mainTip)
	listed, parentsError := opener.git(cancel, command, "rev-list", "--parents", "-n", "1", landing)
	if parentsError != nil {
		return "", fmt.Errorf("reading the parents of the landing %s: %w", landing, parentsError)
	}
	parents := strings.Fields(listed)
	if len(parents) > 0 {
		parents = parents[1:]
	}
	if len(parents) != 1 || parents[0] != mainTip {
		return "", fmt.Errorf(
			"the landing %s has the parents %s, and the Queue takes a landing whose one parent is main's tip %s, so "+
				"nothing was posted",
			landing,
			strings.Join(parents, ", "),
			mainTip,
		)
	}
	named, pathsError := opener.git(cancel, command, "diff", "--name-only", "--no-renames", "-z", mainTip, landing)
	if pathsError != nil {
		return "", fmt.Errorf("reading the paths the landing %s changes: %w", landing, pathsError)
	}
	paths := strings.FieldsFunc(named, func(character rune) bool { return character == 0 })
	if len(paths) == 0 {
		return "", fmt.Errorf("the landing %s changes no path against main's tip %s, so nothing was posted", landing,
			mainTip)
	}
	answer, postError := opener.post(cancel, queueChange{
		Commit:     landing,
		Base:       mainTip,
		Paths:      paths,
		Parent:     opener.parent,
		Supersedes: opener.supersedes,
		Large:      opener.large,
	})
	if postError != nil {
		return "", postError
	}
	if answer.Change == "" {
		return "the Queue took the change and its answer named none: find it on Loom's board before submitting " +
			"again", nil
	}
	state := answer.State
	if state == "" {
		state = "submitted"
	}
	return fmt.Sprintf("%s %s, position %d in the Queue", answer.Change, state, answer.Position), nil
}

// git runs git where the library ran the opener, with its variables less the Queue's, and answers what it printed, as
// it printed it, or an error in git's words when it exited with another code than 0.
func (opener *queueOpener) git(
	cancel context.Context,
	command steward.ToolCommand,
	arguments ...string,
) (string, error) {
	if opener.tools.Find == nil || opener.tools.Run == nil {
		return "", errors.New("submit was handed no way to run git")
	}
	program, findError := opener.tools.Find("git")
	if findError != nil {
		return "", fmt.Errorf("git isn't on the path: %w", findError)
	}
	var output bytes.Buffer
	var said bytes.Buffer
	exit, runError := opener.tools.Run(cancel, steward.ToolCommand{
		Path:           program,
		Arguments:      arguments,
		Directory:      command.Directory,
		Variables:      withoutQueueVariables(command.Variables),
		StandardInput:  strings.NewReader(""),
		StandardOutput: &output,
		StandardError:  &said,
	})
	awaitGitOutput(exit)
	if runError != nil {
		return "", fmt.Errorf("git couldn't be run: %w", runError)
	}
	if exit.Code != 0 {
		return "", fmt.Errorf("git %s exited %d: %s", strings.Join(arguments, " "), exit.Code,
			strings.TrimSpace(said.String()))
	}
	return output.String(), nil
}

// awaitGitOutput waits for a git's output to end once it has exited, for at most gitOutputBound, since something it
// started may hold its output open; past the bound the reading stops, and the wait is only for the readers to return.
func awaitGitOutput(exit steward.ToolExit) {
	if exit.OutputEnded == nil {
		return
	}
	timer := time.NewTimer(gitOutputBound)
	defer timer.Stop()
	select {
	case <-exit.OutputEnded:
		return
	case <-timer.C:
	}
	if exit.StopReading != nil {
		exit.StopReading()
	}
	<-exit.OutputEnded
}

// post posts change to the Queue with the token as its bearer and answers what the Queue said once it took the
// change. A refusal is said in the Queue's words, never the token's: the token rides the Authorization header alone.
// A redirect is never followed, since it would carry the token somewhere the mind never named.
func (opener *queueOpener) post(cancel context.Context, change queueChange) (queueAnswer, error) {
	body, encodeError := json.Marshal(change)
	if encodeError != nil {
		return queueAnswer{}, fmt.Errorf("encoding the change: %w", encodeError)
	}
	request, requestError := http.NewRequestWithContext(cancel, http.MethodPost, opener.endpoint,
		bytes.NewReader(body))
	if requestError != nil {
		return queueAnswer{}, fmt.Errorf("making the request to %s: %w", opener.endpoint, requestError)
	}
	request.Header.Set("Authorization", "Bearer "+opener.token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "adamic-steward-submit")
	client := http.Client{
		Timeout: queueRequestBound,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, postError := client.Do(request)
	if postError != nil {
		return queueAnswer{}, fmt.Errorf(
			"posting the change to %s got no answer, and the Queue may have taken it all the same: find it on "+
				"Loom's board before submitting again: %w",
			opener.endpoint,
			postError,
		)
	}
	defer func() {
		// Ignored: the answer was read whole or its reading failed, and a close that fails loses nothing of it.
		_ = response.Body.Close()
	}()
	read, readError := io.ReadAll(io.LimitReader(response.Body, queueAnswerMostBytes))
	if readError != nil {
		return queueAnswer{}, fmt.Errorf("reading the Queue's answer, HTTP %d: %w", response.StatusCode, readError)
	}
	var answer queueAnswer
	decodeError := json.Unmarshal(read, &answer)
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		said := strings.Join(strings.Fields(answer.Reason+" "+answer.Error), " ")
		if decodeError != nil || said == "" {
			said = strings.Join(strings.Fields(string(read)), " ")
		}
		if answer.Law != "" {
			said += " (" + answer.Law + ")"
		}
		return queueAnswer{}, fmt.Errorf("the Queue refused the change, HTTP %d: %s", response.StatusCode, said)
	}
	if decodeError != nil {
		return queueAnswer{}, fmt.Errorf(
			"the Queue took the change, HTTP %d, and its answer isn't JSON: find it on Loom's board before "+
				"submitting again: %w",
			response.StatusCode,
			decodeError,
		)
	}
	return answer, nil
}

// isFullCommitName says whether text is a commit's full name: 40 lowercase hex digits.
func isFullCommitName(text string) bool {
	return len(text) == 40 && strings.Trim(text, "0123456789abcdef") == ""
}
