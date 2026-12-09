package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// queueStandIn is a server on this machine's loopback standing for Loom's Queue in a test of submit or follow: it
// answers each request as the test says, and keeps each request and its body, so a test reads what was sent. It
// starts with the test and is closed when the test ends.
type queueStandIn struct {
	server   *httptest.Server
	mutex    sync.Mutex
	requests []*http.Request
	bodies   [][]byte
}

// newQueueStandIn starts a stand-in Queue answering every request with status and answer, closed when test ends.
func newQueueStandIn(test *testing.T, status int, answer string) *queueStandIn {
	test.Helper()
	return newQueueStandInAnswering(test, func(*http.Request) (int, http.Header, string) {
		return status, nil, answer
	})
}

// newQueueStandInAnswering starts a stand-in Queue answering each request with what answer says of it, its status,
// headers beside its JSON content type, and body, closed when test ends.
func newQueueStandInAnswering(
	test *testing.T,
	answer func(request *http.Request) (int, http.Header, string),
) *queueStandIn {
	test.Helper()
	standIn := &queueStandIn{}
	standIn.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, readError := io.ReadAll(request.Body)
		if readError != nil {
			test.Errorf("the stand-in Queue couldn't read a request's body: %v", readError)
		}
		standIn.mutex.Lock()
		standIn.requests = append(standIn.requests, request.Clone(request.Context()))
		standIn.bodies = append(standIn.bodies, body)
		standIn.mutex.Unlock()
		status, header, said := answer(request)
		for name, values := range header {
			writer.Header()[name] = values
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		// Ignored: a test reads what the command made of the answer, and a write that fails shows there.
		_, _ = io.WriteString(writer, said)
	}))
	test.Cleanup(standIn.server.Close)
	return standIn
}

// address is the stand-in's address, as `LOOM_QUEUE_URL` names the Queue's.
func (standIn *queueStandIn) address() string {
	return standIn.server.URL
}

// received is every request the stand-in was sent, in order, and each one's body.
func (standIn *queueStandIn) received() ([]*http.Request, [][]byte) {
	standIn.mutex.Lock()
	defer standIn.mutex.Unlock()
	return slices.Clone(standIn.requests), slices.Clone(standIn.bodies)
}
