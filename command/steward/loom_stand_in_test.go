package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// loomStandIn is a server on this machine's loopback standing for a Loom service, the Queue or Zach's Jobs, in a test
// of submit, follow or prove: it answers each request as the test says, and keeps each request and its body, so a test
// reads what was sent. It starts with the test and is closed when the test ends.
type loomStandIn struct {
	server   *httptest.Server
	mutex    sync.Mutex
	requests []*http.Request
	bodies   [][]byte
}

// newLoomStandIn starts a stand-in answering every request with status and answer, closed when test ends.
func newLoomStandIn(test *testing.T, status int, answer string) *loomStandIn {
	test.Helper()
	return newLoomStandInAnswering(test, func(*http.Request) (int, http.Header, string) {
		return status, nil, answer
	})
}

// newLoomStandInAnswering starts a stand-in answering each request with what answer says of it, its status,
// headers beside its JSON content type, and body, closed when test ends.
func newLoomStandInAnswering(
	test *testing.T,
	answer func(request *http.Request) (int, http.Header, string),
) *loomStandIn {
	test.Helper()
	standIn := &loomStandIn{}
	standIn.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, readError := io.ReadAll(request.Body)
		if readError != nil {
			test.Errorf("the stand-in couldn't read a request's body: %v", readError)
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

// address is the stand-in's address, as `LOOM_QUEUE_URL` or `LOOM_JOBS_URL` names the service's.
func (standIn *loomStandIn) address() string {
	return standIn.server.URL
}

// received is every request the stand-in was sent, in order, and each one's body.
func (standIn *loomStandIn) received() ([]*http.Request, [][]byte) {
	standIn.mutex.Lock()
	defer standIn.mutex.Unlock()
	return slices.Clone(standIn.requests), slices.Clone(standIn.bodies)
}
