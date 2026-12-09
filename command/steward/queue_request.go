package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// queueRequestBound is how long the Queue's answer is waited for. The Queue asks GitHub for a change's facts before it
// answers a submit, which takes seconds.
const queueRequestBound = 2 * time.Minute

// queueAnswerMostBytes is the most of one answer of the Queue's read: a change's record, or a page of its events.
const queueAnswerMostBytes = 16 << 20

// readQueueAccess reads the Queue's address and the mind's token from the process's variables, the one place either is
// read, refusing an address the token may not go to and a token no header carries. It answers the Queue's `/changes`
// endpoint and the token.
func readQueueAccess(variables map[string]string) (string, string, error) {
	endpoint, addressError := loomEndpointOf(queueAddressVariable, variables[queueAddressVariable], "/changes")
	if addressError != nil {
		return "", "", addressError
	}
	if tokenError := checkQueueToken(variables[queueTokenVariable]); tokenError != nil {
		return "", "", tokenError
	}
	return endpoint, variables[queueTokenVariable], nil
}

// askLoom sends one request to a Loom service at address, the Queue or Jobs, with the token as its bearer, and
// answers the status, the headers and the body read whole, or why it got no whole answer. The token rides the
// Authorization header alone, never the address, so no error names it; a redirect is never followed, since it would
// carry the token somewhere the mind never named. mind, when set, is the `X-Loom-Mind` the token is bound to, as Jobs
// reads an ask's owner. A body is sent as JSON; nil sends none.
func askLoom(
	cancel context.Context,
	method string,
	address string,
	token string,
	mind string,
	body []byte,
) (int, http.Header, []byte, error) {
	request, requestError := http.NewRequestWithContext(cancel, method, address, bytes.NewReader(body))
	if requestError != nil {
		return 0, nil, nil, fmt.Errorf("making the request to %s: %w", address, requestError)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("User-Agent", "adamic-steward")
	if mind != "" {
		request.Header.Set("X-Loom-Mind", mind)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{
		Timeout: queueRequestBound,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, askError := client.Do(request)
	if askError != nil {
		return 0, nil, nil, askError
	}
	defer func() {
		// Ignored: the answer was read whole or its reading failed, and a close that fails loses nothing of it.
		_ = response.Body.Close()
	}()
	read, readError := io.ReadAll(io.LimitReader(response.Body, queueAnswerMostBytes))
	if readError != nil {
		return 0, nil, nil, fmt.Errorf("reading the Queue's answer, HTTP %d: %w", response.StatusCode, readError)
	}
	return response.StatusCode, response.Header, read, nil
}

// queueSaid is what the Queue said in a refusal: its reason, or its door's error, with the law that refused when it
// names one, or the answer's own text, its whitespace folded, when it holds neither.
func queueSaid(read []byte) string {
	var answer queueAnswer
	decodeError := json.Unmarshal(read, &answer)
	said := strings.Join(strings.Fields(answer.Reason+" "+answer.Error), " ")
	if decodeError != nil || said == "" {
		said = strings.Join(strings.Fields(string(read)), " ")
	}
	if answer.Law != "" {
		said += " (" + answer.Law + ")"
	}
	return said
}
