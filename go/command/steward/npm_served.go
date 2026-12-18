package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/steward"
)

// npm-served waits until registry.npmjs.org serves packages at a version, for the release workflow's npm job, which
// publishes each package and then waits here before the next (#ysw65t2). npm accepts a publish before it serves it,
// and has answered a publish with success and then never stored it: cohere's dispatcher, 0.2.1053, had no version in
// either document and a 404 tarball 40 minutes on (cohere's #1061, #sre66t7). So the job republishes a package this
// wait reports unserved, three rounds, and fails naming it after the third. The wait is cohere's
// internal/release/npm_registry: both of a package's documents must hold the version, read the way an install reads
// them.
//
//	go tool steward npm-served --version <version> [--bound 10m] [--interval 15s] --packages <package>,...
//
// The library takes no list of positionals, so the packages come joined by commas in --packages, and
// runNpmServedPackages hands them to this reader as its arguments after the flags.
//
// It exits 0 once every package is served, 1 when the bound passes with one unserved, naming each and why, and 2 for
// arguments it can't read, so a mistyped call never reads as a registry that lags.
const npmServedCommand = "npm-served"

// npmRegistry is the registry a consumer's npm installs from.
const npmRegistry = "https://registry.npmjs.org"

// npmFullDocumentAccept and npmInstallDocumentAccept are the two Accept headers npm sends for a package's document
// (pacote's registry fetcher): the full document `npm view` reads, and the abbreviated one `npm install` reads. The
// registry serves them as separate responses, so one can hold a version the other doesn't yet, and a package counts as
// served only when both hold it.
const (
	npmFullDocumentAccept    = "application/json"
	npmInstallDocumentAccept = "application/vnd.npm.install-v1+json; q=1.0, application/json; q=0.8, */*"
)

// npmDocuments are the two documents read for each package, each with the name an unserved package's reason gives it.
var npmDocuments = []struct {
	name   string
	accept string
}{
	{name: "full document", accept: npmFullDocumentAccept},
	{name: "install document", accept: npmInstallDocumentAccept},
}

// npmRequestTimeout bounds one read of one document, so a stalled connection is one failed poll rather than a wait that
// never reaches its bound.
const npmRequestTimeout = 30 * time.Second

// npmFetch reads the document at url with the Accept header given and answers its HTTP status and body. An error is no
// answer at all, such as a refused connection or a timeout, which the wait reads again like any other unserved read.
type npmFetch func(url string, accept string) (int, []byte, error)

// npmPoll is how a wait reaches the registry and passes time, handed in so a test answers from a fake registry on a
// fake clock and takes no real time.
type npmPoll struct {
	fetch npmFetch
	now   func() time.Time
	sleep func(time.Duration)
	// interval is the time between one poll's start and the next one's, and bound how long the wait lasts: it polls
	// once more at the bound, then fails.
	interval time.Duration
	bound    time.Duration
	// waiting hears every poll before the bound that leaves a package unserved, so a long wait says what it waits on.
	waiting func([]npmUnserved)
}

// npmUnserved is one package the registry didn't serve at the version on a poll, and why.
type npmUnserved struct {
	name   string
	reason string
}

// npmDocumentAddress is a package's document. A scoped name's slash is escaped as npm escapes it, so the wait reads the
// same address, and the same cached response, an install does.
func npmDocumentAddress(name string) string {
	return npmRegistry + "/" + strings.Replace(name, "/", "%2f", 1)
}

// waitUntilServed polls the registry until every one of names is served at version, and answers nothing then. Past
// the bound it answers each package still unserved, with the reason its last poll gave. Every package is read on every
// poll, the served ones too, since a cache in front of the registry can answer one poll from a copy that holds the
// version and the next from one that doesn't yet.
func waitUntilServed(version string, names []string, poll npmPoll) ([]npmUnserved, error) {
	if poll.interval <= 0 || poll.bound < 0 {
		return nil, fmt.Errorf("a wait needs an interval above zero and a bound of zero or more, and was given %s "+
			"and %s", poll.interval, poll.bound)
	}
	// No package at all would pass on the first poll having read nothing.
	if len(names) == 0 {
		return nil, errors.New("no package was named, so nothing could show npm serves " + version)
	}
	deadline := poll.now().Add(poll.bound)
	for {
		var unserved []npmUnserved
		for _, name := range names {
			if reason := npmUnservedReason(poll.fetch, name, version); reason != "" {
				unserved = append(unserved, npmUnserved{name: name, reason: reason})
			}
		}
		if len(unserved) == 0 {
			return nil, nil
		}
		remaining := deadline.Sub(poll.now())
		if remaining <= 0 {
			return unserved, nil
		}
		if poll.waiting != nil {
			poll.waiting(unserved)
		}
		// The last sleep ends at the bound, so the final poll reads the registry at the bound and not before.
		poll.sleep(min(poll.interval, remaining))
	}
}

// npmUnservedReason reads both of a package's documents and says why the package isn't served at version, or answers
// "" when both hold it.
func npmUnservedReason(fetch npmFetch, name string, version string) string {
	for _, document := range npmDocuments {
		status, body, fetchError := fetch(npmDocumentAddress(name), document.accept)
		switch {
		case fetchError != nil:
			return "its " + document.name + " gave no answer: " + fetchError.Error()
		case status == http.StatusNotFound:
			return "its " + document.name + " is not found"
		case status != http.StatusOK:
			return fmt.Sprintf("its %s answered HTTP %d", document.name, status)
		}
		// Only the versions are read, by key: a document names every version it serves under `versions`, and the
		// rest of it, dist-tags included, can move ahead of them.
		var parsed struct {
			Versions map[string]json.RawMessage `json:"versions"`
		}
		if unmarshalError := json.Unmarshal(body, &parsed); unmarshalError != nil {
			return "its " + document.name + " isn't a document: " + unmarshalError.Error()
		}
		if _, holds := parsed.Versions[version]; !holds {
			return "its " + document.name + " holds no " + version
		}
	}
	return ""
}

// npmFetchOverHttp is the fetch a release waits with, reading each document from the registry through client. It asks
// for nothing a consumer's npm doesn't, no header that would skip the registry's cache, since what the wait must see is
// what an install sees.
func npmFetchOverHttp(client *http.Client) npmFetch {
	return func(url string, accept string) (int, []byte, error) {
		request, requestError := http.NewRequest(http.MethodGet, url, nil)
		if requestError != nil {
			return 0, nil, requestError
		}
		request.Header.Set("Accept", accept)
		response, responseError := client.Do(request)
		if responseError != nil {
			return 0, nil, responseError
		}
		// Ignored: the body is read to its end below or its read fails, and either way a failed close loses nothing.
		defer response.Body.Close()
		body, readError := io.ReadAll(response.Body)
		if readError != nil {
			return 0, nil, readError
		}
		return response.StatusCode, body, nil
	}
}

// runNpmServed is npm-served against the real registry on the real clock.
func runNpmServed(arguments []string, environment steward.Environment) int {
	return npmServed(arguments, environment, npmPoll{
		fetch: npmFetchOverHttp(&http.Client{Timeout: npmRequestTimeout}),
		now:   time.Now,
		sleep: time.Sleep,
	})
}

// npmServed is npm-served's arguments read and its wait run with poll's fetch and clock, the interval and bound taken
// from the arguments.
func npmServed(arguments []string, environment steward.Environment, poll npmPoll) int {
	flags := flag.NewFlagSet(npmServedCommand, flag.ContinueOnError)
	flags.SetOutput(environment.StandardError)
	version := flags.String("version", "", "the version every package must be served at")
	flags.DurationVar(&poll.interval, "interval", 15*time.Second, "the time between polls")
	flags.DurationVar(&poll.bound, "bound", 10*time.Minute, "how long to wait before failing")
	if parseError := flags.Parse(arguments); parseError != nil {
		return refusedExitCode
	}
	if *version == "" || flags.NArg() == 0 {
		// Ignored: exit 2 already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "usage: steward %s --version <version> [--bound 10m] "+
			"[--interval 15s] <package>...\n", npmServedCommand)
		return refusedExitCode
	}
	started := poll.now()
	poll.waiting = func(unserved []npmUnserved) {
		// Ignored: a progress line that fails to print changes nothing about the wait.
		fmt.Fprintf(environment.StandardOutput, "npm-served: after %s, unserved at %s: %s\n",
			poll.now().Sub(started).Round(time.Second), *version, npmUnservedList(unserved))
	}
	unserved, waitError := waitUntilServed(*version, flags.Args(), poll)
	if waitError != nil {
		// Ignored: exit 2 already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "npm-served: %v\n", waitError)
		return refusedExitCode
	}
	if len(unserved) > 0 {
		// Ignored: exit 1 already reports the failure, and standard error is the only place left to say which.
		fmt.Fprintf(environment.StandardError, "npm-served: %s doesn't serve %d of the packages at %s within %s: %s\n",
			npmRegistry, len(unserved), *version, poll.bound, npmUnservedList(unserved))
		return 1
	}
	// Ignored: the exit code is the verdict, and this line only reports it.
	fmt.Fprintf(environment.StandardOutput, "npm-served: %s serves all %d packages at %s, after %s\n", npmRegistry,
		flags.NArg(), *version, poll.now().Sub(started).Round(time.Second))
	return 0
}

// npmUnservedList names each unserved package with its reason, for a line a person reads.
func npmUnservedList(unserved []npmUnserved) string {
	described := make([]string, 0, len(unserved))
	for _, each := range unserved {
		described = append(described, each.name+" ("+each.reason+")")
	}
	return strings.Join(described, ", ")
}
