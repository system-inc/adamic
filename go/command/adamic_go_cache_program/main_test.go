package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Not parallel: this subprocess entry point owns stdin/stdout and exits the process.
func TestHelperProcess(test *testing.T) {
	if os.Getenv("ADAMIC_CACHE_HELPER") != "1" {
		return
	}
	if runError := run(os.Stdin, os.Stdout, os.Stderr); runError != nil {
		// stdout is the protocol the parent reads, so the reason goes to stderr, where transact and go show it, and
		// the exit is taken here, as main takes it, so the test's own verdict never lands on stdout.
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic-gocacheprog:", runError)
		test.Fail()
		os.Exit(1)
	}
	os.Exit(0)
}

type store struct {
	mutex    sync.Mutex
	data     map[string][]byte
	requests []string
}

func fakeStore(test *testing.T) (*store, *httptest.Server) {
	test.Helper()
	store := &store{data: map[string][]byte{}}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		store.mutex.Lock()
		defer store.mutex.Unlock()
		store.requests = append(store.requests, request.Method+" "+request.URL.Path)
		switch request.Method {
		case "PUT":
			if request.Header.Get("Authorization") != "Bearer test-token" {
				writer.WriteHeader(401)
				return
			}
			content, readError := io.ReadAll(request.Body)
			if readError != nil {
				test.Errorf("reading the put to %s: %v", request.URL.Path, readError)
				writer.WriteHeader(500)
				return
			}
			if old, ok := store.data[request.URL.Path]; ok &&
				strings.HasPrefix(request.URL.Path, "/refs/") &&
				!bytes.Equal(old, content) {
				writer.WriteHeader(409)
				return
			}
			store.data[request.URL.Path] = content
			writer.WriteHeader(201)
		case "GET":
			stored, ok := store.data[request.URL.Path]
			if !ok {
				writer.WriteHeader(404)
				return
			}
			if _, writeError := writer.Write(stored); writeError != nil {
				test.Errorf("answering the get of %s: %v", request.URL.Path, writeError)
			}
		}
	}))
	test.Cleanup(server.Close)
	return store, server
}

// helperSettings are what the helper process reads, pointed at a test's own store and directory.
func helperSettings(dir, url, trust, token string) map[string]string {
	return map[string]string{
		"ADAMIC_CACHE_HELPER":  "1",
		"ADAMIC_GOCACHE_DIR":   dir,
		"ADAMIC_GOCACHE_STORE": url,
		"ADAMIC_GOCACHE_WRITE": url,
		"ADAMIC_GOCACHE_TRUST": trust,
		"ADAMIC_GOCACHE_TOKEN": token,
		"GOWORK":               "off",
		"GOCACHEPROG":          "",
	}
}

// helperEnvironment is this process's environment with helperSettings over it, for the helper, a copy of this test
// binary.
func helperEnvironment(dir, url, trust, token string) []string {
	overrides := helperSettings(dir, url, trust, token)
	result := []string{}
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if _, ok := overrides[key]; !ok {
			result = append(result, value)
		}
	}
	for key, value := range overrides {
		result = append(result, key+"="+value)
	}
	return result
}

func tokenFile(test *testing.T) string {
	test.Helper()
	tokenPath := filepath.Join(test.TempDir(), "token")
	if writeError := os.WriteFile(tokenPath, []byte("test-token\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return tokenPath
}

func transact(test *testing.T, dir, url, trust, token string, sent request, body []byte) (response, string) {
	test.Helper()
	command := exec.CommandContext(test.Context(), os.Args[0], "-test.run=^TestHelperProcess$")
	command.Env = helperEnvironment(dir, url, trust, token)
	var input bytes.Buffer
	var stderr bytes.Buffer
	var stdout bytes.Buffer
	enc := json.NewEncoder(&input)
	if encodeError := enc.Encode(sent); encodeError != nil {
		test.Fatal(encodeError)
	}
	if sent.Command == "put" && sent.BodySize > 0 {
		if encodeError := enc.Encode(body); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	if encodeError := enc.Encode(request{Id: 99, Command: "close"}); encodeError != nil {
		test.Fatal(encodeError)
	}
	command.Stdin = &input
	if runError := child_guard.CaptureTo(test_deadline.Context(test), command, &stdout, &stderr); runError != nil {
		test.Fatalf("helper: %v: %s", runError, stderr.String())
	}
	dec := json.NewDecoder(&stdout)
	var hello response
	var out response
	var close response
	if decodeError := dec.Decode(&hello); decodeError != nil {
		test.Fatal(decodeError)
	}
	if hello.Id != 0 || len(hello.KnownCommands) != 3 {
		test.Fatalf("capabilities: %+v", hello)
	}
	if decodeError := dec.Decode(&out); decodeError != nil {
		test.Fatal(decodeError)
	}
	if decodeError := dec.Decode(&close); decodeError != nil {
		test.Fatal(decodeError)
	}
	if out.Id != sent.Id || close.Id != 99 || out.Error != "" {
		test.Fatalf("responses: %+v %+v", out, close)
	}
	return out, stderr.String()
}

func putRequest(body []byte) request {
	action := sha256.Sum256([]byte("action"))
	output := sha256.Sum256(body)
	return request{Id: 1, Command: "put", ActionId: action[:], OutputId: output[:], BodySize: int64(len(body))}
}

func getRequest() request {
	action := sha256.Sum256([]byte("action"))
	return request{Id: 2, Command: "get", ActionId: action[:]}
}

func TestSharedCache(test *testing.T) {
	test.Parallel()
	_, srv := fakeStore(test)
	body := []byte("compiled output")
	token := tokenFile(test)
	transact(test, test.TempDir(), srv.URL, "main", token, putRequest(body), body)
	out, _ := transact(test, test.TempDir(), srv.URL, "main", "", getRequest(), nil)
	if out.Miss || out.Size != int64(len(body)) {
		test.Fatalf("get: %+v", out)
	}
	got, readError := os.ReadFile(out.DiskPath)
	if readError != nil || !bytes.Equal(got, body) {
		test.Fatalf("body: %q, %v", got, readError)
	}
}

func TestPoisoning(test *testing.T) {
	test.Parallel()
	for _, tampered := range []string{"poisoned output", "compiled output plus extra bytes"} {
		test.Run(tampered, func(test *testing.T) {
			test.Parallel()
			store, srv := fakeStore(test)
			body := []byte("compiled output")
			transact(test, test.TempDir(), srv.URL, "main", tokenFile(test), putRequest(body), body)
			store.mutex.Lock()
			store.data["/blobs/"+digest(body)] = []byte(tampered)
			store.mutex.Unlock()
			out, log := transact(test, test.TempDir(), srv.URL, "main", "", getRequest(), nil)
			if !out.Miss || !strings.Contains(log, "cache poisoning") {
				test.Fatalf("response %+v; log %q", out, log)
			}
		})
	}
}

func TestUnavailable(test *testing.T) {
	test.Parallel()
	_, srv := fakeStore(test)
	srv.Close()
	out, _ := transact(test, test.TempDir(), srv.URL, "main", "", getRequest(), nil)
	if !out.Miss {
		test.Fatal("expected miss")
	}
}

func TestNoToken(test *testing.T) {
	test.Parallel()
	store, srv := fakeStore(test)
	body := []byte("compiled output")
	dir := test.TempDir()
	transact(test, dir, srv.URL, "main", "", putRequest(body), body)
	out, _ := transact(test, dir, srv.URL, "main", "", getRequest(), nil)
	if out.Miss {
		test.Fatal("local miss")
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if len(store.requests) != 0 {
		test.Fatalf("unexpected network: %v", store.requests)
	}
}

func TestTrustSplit(test *testing.T) {
	test.Parallel()
	store, srv := fakeStore(test)
	body := []byte("compiled output")
	transact(test, test.TempDir(), srv.URL, "", tokenFile(test), putRequest(body), body)
	out, _ := transact(test, test.TempDir(), srv.URL, "main", "", getRequest(), nil)
	if !out.Miss {
		test.Fatal("trusted reader used candidate")
	}
	store.mutex.Lock()
	for _, request := range store.requests {
		if strings.HasPrefix(request, "PUT /refs/gocache/") ||
			strings.HasPrefix(request, "GET /refs/gocache-candidate/") {
			test.Fatalf("wrong namespace: %s", request)
		}
	}
	store.mutex.Unlock()
	out, _ = transact(test, test.TempDir(), srv.URL, "", "", getRequest(), nil)
	if out.Miss {
		test.Fatal("candidate reader missed")
	}
}

func TestRefConflict(test *testing.T) {
	test.Parallel()
	_, srv := fakeStore(test)
	token := tokenFile(test)
	body := []byte("first")
	transact(test, test.TempDir(), srv.URL, "main", token, putRequest(body), body)
	body = []byte("second")
	dir := test.TempDir()
	_, log := transact(test, dir, srv.URL, "main", token, putRequest(body), body)
	if !strings.Contains(log, "ref conflict") {
		test.Fatal(log)
	}
	out, _ := transact(test, dir, srv.URL, "main", "", getRequest(), nil)
	got, readError := os.ReadFile(out.DiskPath)
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(got, body) {
		test.Fatalf("local entry: %q", got)
	}
}

func TestEmptyBody(test *testing.T) {
	test.Parallel()
	_, srv := fakeStore(test)
	transact(test, test.TempDir(), srv.URL, "main", tokenFile(test), putRequest(nil), nil)
	out, _ := transact(test, test.TempDir(), srv.URL, "main", "", getRequest(), nil)
	if out.Miss || out.Size != 0 {
		test.Fatalf("get: %+v", out)
	}
}

func runGo(test *testing.T, dir, url, token string, arguments ...string) (string, time.Duration) {
	test.Helper()
	// `runtime.GOROOT` is empty in a test binary built with -trimpath, so the go command is toolchain's, and it runs
	// with toolchain's environment, the helper's settings over it: go hands them to the helper it starts as
	// `GOCACHEPROG`. A go test that's running has a Go, so toolchain not finding one is the box's, said red: a skip
	// here is recorded as a pass, a green that never ran the case, and no key holds where toolchain looks.
	goCommand, pathError := toolchain.Path("go")
	if pathError != nil {
		test.Fatalf("no go command: %v", pathError)
	}
	command := exec.CommandContext(test.Context(), goCommand, arguments...)
	command.Dir = dir
	var settings []string
	for key, value := range helperSettings(test.TempDir(), url, "main", token) {
		settings = append(settings, key+"="+value)
	}
	command.Env = toolchain.Environment(append(
		settings,
		"GOCACHE="+test.TempDir(),
		"GOCACHEPROG="+fmt.Sprintf("%q -test.run=^TestHelperProcess$", os.Args[0]),
		"GOMAXPROCS=4",
	)...)
	start := time.Now()
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	elapsed := time.Since(start)
	if captureError != nil {
		test.Fatalf("go %v: %v\n%s%s", arguments, captureError, stdout, stderr)
	}
	// Both streams, as the callers read them: -x writes the commands it runs to stderr.
	return string(stdout) + string(stderr), elapsed
}

func TestGoBuildEndToEnd(test *testing.T) {
	test.Parallel()
	_, srv := fakeStore(test)
	dir := test.TempDir()
	token := tokenFile(test)
	if writeError := os.WriteFile(
		filepath.Join(dir, "go.mod"),
		[]byte("module cachetest\n\ngo 1.24\n"),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(
		filepath.Join(dir, "tiny.go"),
		[]byte("package cachetest\nfunc Add(a,b int) int { return a+b }\n"),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	cold, _ := runGo(test, dir, srv.URL, token, "build", "-x", ".")
	warm, _ := runGo(test, dir, srv.URL, "", "build", "-x", ".")
	if !strings.Contains(cold, "/compile ") {
		test.Fatalf("cold build did not compile: %s", cold)
	}
	if strings.Contains(warm, "/compile ") {
		test.Fatalf("warm build compiled: %s", warm)
	}
}

func TestRecordPoisoning(test *testing.T) {
	test.Parallel()
	store, srv := fakeStore(test)
	body := []byte("compiled output")
	transact(test, test.TempDir(), srv.URL, "main", tokenFile(test), putRequest(body), body)
	store.mutex.Lock()
	for key, value := range store.data {
		if strings.HasPrefix(key, "/blobs/") && !bytes.Equal(value, body) {
			store.data[key] = []byte(`{"size":0}`)
		}
	}
	store.mutex.Unlock()
	out, log := transact(test, test.TempDir(), srv.URL, "main", "", getRequest(), nil)
	if !out.Miss || !strings.Contains(log, "cache poisoning") {
		test.Fatalf("response %+v; log %q", out, log)
	}
}

func TestTrustedLocalIsolation(test *testing.T) {
	test.Parallel()
	_, srv := fakeStore(test)
	body := []byte("compiled output")
	dir := test.TempDir()
	transact(test, dir, srv.URL, "", "", putRequest(body), body)
	out, _ := transact(test, dir, "off", "main", "", getRequest(), nil)
	if !out.Miss {
		test.Fatal("trusted reader used local candidate")
	}
}

func TestLocalPoisoning(test *testing.T) {
	test.Parallel()
	body := []byte("compiled output")
	dir := test.TempDir()
	out, _ := transact(test, dir, "off", "main", "", putRequest(body), body)
	if writeError := os.WriteFile(out.DiskPath, []byte("tampered"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	out, log := transact(test, dir, "off", "main", "", getRequest(), nil)
	if !out.Miss || !strings.Contains(log, "cache poisoning") {
		test.Fatalf("response %+v; log %q", out, log)
	}
}

func TestFailedWritesKeepLocal(test *testing.T) {
	test.Parallel()
	srv := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) { writer.WriteHeader(500) }),
	)
	defer srv.Close()
	body := []byte("compiled output")
	dir := test.TempDir()
	out, log := transact(test, dir, srv.URL, "main", tokenFile(test), putRequest(body), body)
	if out.DiskPath == "" || !strings.Contains(log, "HTTP 500") {
		test.Fatalf("response %+v; log %q", out, log)
	}
	out, _ = transact(test, dir, "off", "main", "", getRequest(), nil)
	if out.Miss {
		test.Fatal("remote failure lost local entry")
	}
}

func TestMissingTokenWritesNothing(test *testing.T) {
	test.Parallel()
	store, srv := fakeStore(test)
	body := []byte("compiled output")
	_, log := transact(
		test,
		test.TempDir(),
		srv.URL,
		"main",
		filepath.Join(test.TempDir(), "missing-token"),
		putRequest(body),
		body,
	)
	if !strings.Contains(log, "token unavailable") {
		test.Fatal(log)
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if len(store.requests) != 0 {
		test.Fatalf("unexpected network: %v", store.requests)
	}
}

func TestCandidateReadsMainFirst(test *testing.T) {
	test.Parallel()
	store, srv := fakeStore(test)
	token := tokenFile(test)
	transact(test, test.TempDir(), srv.URL, "", token, putRequest([]byte("candidate")), []byte("candidate"))
	transact(test, test.TempDir(), srv.URL, "main", token, putRequest([]byte("main")), []byte("main"))
	store.mutex.Lock()
	store.requests = nil
	store.mutex.Unlock()
	out, _ := transact(test, test.TempDir(), srv.URL, "", "", getRequest(), nil)
	content, readError := os.ReadFile(out.DiskPath)
	if readError != nil {
		test.Fatalf("expected main: %+v: %v", out, readError)
	}
	if out.Miss || string(content) != "main" {
		test.Fatalf("expected main: %+v %q", out, content)
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for _, request := range store.requests {
		if strings.HasPrefix(request, "GET /refs/gocache-candidate/") {
			test.Fatalf("unnecessary candidate read: %s", request)
		}
	}
}

func TestPoisoningStopsFallback(test *testing.T) {
	test.Parallel()
	store, srv := fakeStore(test)
	token := tokenFile(test)
	transact(test, test.TempDir(), srv.URL, "", token, putRequest([]byte("candidate")), []byte("candidate"))
	transact(test, test.TempDir(), srv.URL, "main", token, putRequest([]byte("main")), []byte("main"))
	store.mutex.Lock()
	store.data["/blobs/"+digest([]byte("main"))] = []byte("evil")
	store.mutex.Unlock()
	out, log := transact(test, test.TempDir(), srv.URL, "", "", getRequest(), nil)
	if !out.Miss || !strings.Contains(log, "cache poisoning") {
		test.Fatalf("response %+v; log %q", out, log)
	}
}

// writeLikeGo frames a request the way cmd/go's writeToChild does: JSON, a
// blank line, then for a put the base64 body as a quoted line.
func writeLikeGo(buffer *bytes.Buffer, sent request, body []byte) {
	encoded, marshalError := json.Marshal(sent)
	if marshalError != nil {
		// Invariant: a request holds only integers, strings and bytes, each of which json always encodes.
		panic(marshalError)
	}
	buffer.Write(encoded)
	buffer.WriteString("\n\n")
	if sent.Command == "put" && sent.BodySize > 0 {
		buffer.WriteString(`"` + base64.StdEncoding.EncodeToString(body) + "\"\n")
	}
}

func serveStream(test *testing.T, cache *cache, input []byte) (map[int64]response, error) {
	test.Helper()
	var output bytes.Buffer
	serveError := serve(cache, bytes.NewReader(input), &output)
	responses := map[int64]response{}
	dec := json.NewDecoder(&output)
	for {
		var response response
		if dec.Decode(&response) != nil {
			break
		}
		if _, ok := responses[response.Id]; ok {
			test.Fatalf("duplicate response for ID %d", response.Id)
		}
		responses[response.Id] = response
	}
	return responses, serveError
}

func localCache(test *testing.T) (*cache, *bytes.Buffer) {
	var log bytes.Buffer
	return &cache{dir: test.TempDir(), namespace: "gocache", stderr: &log, client: http.DefaultClient}, &log
}

// Go abandons a put whose body changed size mid-copy and writes the next
// request straight after the truncated base64, on the same line.
func TestAbandonedPutResyncs(test *testing.T) {
	test.Parallel()
	cache, log := localCache(test)
	body := []byte("compiled output")
	var input bytes.Buffer
	writeLikeGo(&input, putRequest(body), body)
	action := sha256.Sum256([]byte("abandoned"))
	output := sha256.Sum256([]byte("changed"))
	abandoned := request{Id: 2, Command: "put", ActionId: action[:], OutputId: output[:], BodySize: 4096}
	encoded, marshalError := json.Marshal(abandoned)
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	input.Write(encoded)
	input.WriteString("\n\n\"" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), 300))[:100])
	writeLikeGo(&input, request{Id: 3, Command: "get", ActionId: action[:]}, nil)
	get := getRequest()
	get.Id = 4
	writeLikeGo(&input, get, nil)
	writeLikeGo(&input, request{Id: 5, Command: "close"}, nil)
	responses, serveStreamError := serveStream(test, cache, input.Bytes())
	if serveStreamError != nil {
		test.Fatalf("serve: %v", serveStreamError)
	}
	if response, ok := responses[2]; ok {
		test.Fatalf("answered the abandoned put: %+v", response)
	}
	if response, ok := responses[1]; !ok || response.Error != "" || response.DiskPath == "" {
		test.Fatalf("valid put: %+v", response)
	}
	if response, ok := responses[3]; !ok || !response.Miss {
		test.Fatalf("get after the abandoned body: %+v", response)
	}
	if _, ok := responses[4]; !ok {
		test.Fatal("following get unanswered")
	}
	if _, ok := responses[5]; !ok || len(responses) != 5 {
		test.Fatalf("responses: %+v", responses)
	}
	want := fmt.Sprintf(
		"put 2 abandoned mid-body by go: action %s, BodySize 4096, 100 base64 bytes arrived",
		hex.EncodeToString(action[:]),
	)
	if !strings.Contains(log.String(), want) {
		test.Fatalf("log %q", log.String())
	}
	input.Reset()
	writeLikeGo(&input, getRequest(), nil)
	writeLikeGo(&input, request{Id: 3, Command: "close"}, nil)
	responses, serveStreamError = serveStream(test, cache, input.Bytes())
	got, readError := os.ReadFile(responses[2].DiskPath)
	if serveStreamError != nil || responses[2].Miss || readError != nil || !bytes.Equal(got, body) {
		test.Fatalf("valid put not served: %+v %q %v %v", responses[2], got, serveStreamError, readError)
	}
}

func TestAbandonedPutAtEof(test *testing.T) {
	test.Parallel()
	for _, tail := range []string{"", "\"QUJD", "\"QUJD\n"} {
		test.Run(fmt.Sprintf("%q", tail), func(test *testing.T) {
			test.Parallel()
			cache, log := localCache(test)
			encoded, marshalError := json.Marshal(putRequest([]byte("never arrives")))
			if marshalError != nil {
				test.Fatal(marshalError)
			}
			responses, serveStreamError := serveStream(test, cache, append(encoded, "\n\n"+tail...))
			if serveStreamError != nil {
				test.Fatalf("serve: %v", serveStreamError)
			}
			if _, ok := responses[1]; ok || len(responses) != 1 {
				test.Fatalf("responses: %+v", responses)
			}
			if !strings.Contains(log.String(), "put 1 abandoned mid-body") {
				test.Fatalf("log %q", log.String())
			}
		})
	}
}
