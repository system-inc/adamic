package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/steward"
)

// npmFakeDocument is one document's answer on a poll: its status, and the versions it holds when the status is 200,
// or a failure to answer at all.
type npmFakeDocument struct {
	status   int
	versions []string
	failure  error
}

// npmFakeRegistry answers each package's two documents from the poll it is read on, the last answer repeated past the
// end, on a clock that moves only when the wait sleeps, so a test takes no real time and counts the polls.
type npmFakeRegistry struct {
	test     *testing.T
	full     map[string][]npmFakeDocument
	install  map[string][]npmFakeDocument
	clock    time.Time
	polls    int
	sleeps   []time.Duration
	unserved [][]npmUnserved
}

// poll is a wait on this registry with interval and bound.
func (registry *npmFakeRegistry) poll(interval time.Duration, bound time.Duration) npmPoll {
	return npmPoll{
		fetch:    registry.fetch,
		now:      func() time.Time { return registry.clock },
		sleep:    registry.sleep,
		interval: interval,
		bound:    bound,
		waiting:  func(unserved []npmUnserved) { registry.unserved = append(registry.unserved, unserved) },
	}
}

func (registry *npmFakeRegistry) sleep(duration time.Duration) {
	registry.sleeps = append(registry.sleeps, duration)
	registry.clock = registry.clock.Add(duration)
	registry.polls++
}

func (registry *npmFakeRegistry) fetch(url string, accept string) (int, []byte, error) {
	name, found := strings.CutPrefix(url, npmRegistry+"/")
	if !found {
		registry.test.Errorf("the wait read %s, which isn't the registry's", url)
	}
	name = strings.Replace(name, "%2f", "/", 1)
	documents := registry.full
	if accept == npmInstallDocumentAccept {
		documents = registry.install
	} else if accept != npmFullDocumentAccept {
		registry.test.Errorf("the wait asked for %s with Accept %q, which npm never sends", name, accept)
	}
	answers, known := documents[name]
	if !known || len(answers) == 0 {
		return 404, []byte(`{"error":"Not found"}`), nil
	}
	answer := answers[min(registry.polls, len(answers)-1)]
	if answer.failure != nil {
		return 0, nil, answer.failure
	}
	var body strings.Builder
	body.WriteString(`{"name":"` + name + `","dist-tags":{"latest":"9.9.9"},"versions":{`)
	for index, version := range answer.versions {
		if index > 0 {
			body.WriteString(",")
		}
		body.WriteString(`"` + version + `":{}`)
	}
	body.WriteString("}}")
	return answer.status, []byte(body.String()), nil
}

// npmHolds is a 200 holding versions; npmLacks the same without the release's.
func npmHolds(versions ...string) npmFakeDocument {
	return npmFakeDocument{status: 200, versions: versions}
}

var npmLacks = npmHolds("0.7.4379")

// A package is served only once both of its documents hold the version: the full document holding it while the
// install document doesn't yet keeps the wait polling, every package is read on every poll, and the wait ends on the
// poll that finds both. Mutant: the install document never read (red: the wait ends on the first poll, before an
// install could resolve the version).
func TestNpmServedWaitsForBothDocuments(test *testing.T) {
	test.Parallel()
	registry := &npmFakeRegistry{
		test: test,
		full: map[string][]npmFakeDocument{
			"@system-inc/adamic": {npmHolds("0.7.4379", "0.7.4380")},
			"adamic":             {npmHolds("0.7.4380")},
		},
		install: map[string][]npmFakeDocument{
			"@system-inc/adamic": {npmLacks, npmLacks, npmHolds("0.7.4379", "0.7.4380")},
			"adamic":             {npmHolds("0.7.4380")},
		},
	}
	unserved, waitError := waitUntilServed("0.7.4380", []string{"@system-inc/adamic", "adamic"},
		registry.poll(15*time.Second, 10*time.Minute))
	if waitError != nil || len(unserved) != 0 {
		test.Fatalf("the wait answered %v, %v, want both served", unserved, waitError)
	}
	if want := []time.Duration{15 * time.Second, 15 * time.Second}; !slices.Equal(registry.sleeps, want) {
		test.Errorf("the wait slept %v, want %v: it ends on the third poll, the first with both documents",
			registry.sleeps, want)
	}
	want := []npmUnserved{{name: "@system-inc/adamic", reason: "its install document holds no 0.7.4380"}}
	if len(registry.unserved) != 2 || !slices.Equal(registry.unserved[0], want) {
		test.Errorf("the wait heard %v, want %v on each of the two polls before", registry.unserved, want)
	}
}

// Past its bound the wait answers each package still unserved with its last poll's reason, a document not found, an
// answer other than 200, or no answer, and none that were served; its last poll is at the bound and not before.
func TestNpmServedNamesEachPackageUnservedAtItsBound(test *testing.T) {
	test.Parallel()
	started := time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)
	registry := &npmFakeRegistry{
		test:  test,
		clock: started,
		full: map[string][]npmFakeDocument{
			"@system-inc/adamic-linux-x64": {npmHolds("0.7.4380")},
			"@system-inc/adamic":           {{status: 503}},
			"adamic":                       {{failure: errors.New("connection reset")}},
		},
		install: map[string][]npmFakeDocument{
			"@system-inc/adamic-linux-x64": {npmHolds("0.7.4380")},
			"@system-inc/adamic":           {npmHolds("0.7.4380")},
			"adamic":                       {npmHolds("0.7.4380")},
		},
	}
	unserved, waitError := waitUntilServed(
		"0.7.4380",
		[]string{"@system-inc/adamic-linux-x64", "@system-inc/adamic", "adamic", "@system-inc/adamic-darwin-arm64"},
		registry.poll(4*time.Minute, 10*time.Minute),
	)
	if waitError != nil {
		test.Fatal(waitError)
	}
	want := []npmUnserved{
		{name: "@system-inc/adamic", reason: "its full document answered HTTP 503"},
		{name: "adamic", reason: "its full document gave no answer: connection reset"},
		{name: "@system-inc/adamic-darwin-arm64", reason: "its full document is not found"},
	}
	if !slices.Equal(unserved, want) {
		test.Errorf("the wait answered %v, want %v", unserved, want)
	}
	if want := []time.Duration{4 * time.Minute, 4 * time.Minute, 2 * time.Minute}; !slices.Equal(registry.sleeps,
		want) {
		test.Errorf("the wait slept %v, want %v, its last poll at the bound", registry.sleeps, want)
	}
	if elapsed := registry.clock.Sub(started); elapsed != 10*time.Minute {
		test.Errorf("the wait ended %s after it started, want at its bound, 10m", elapsed)
	}
}

// The wait reads the address an install reads, a scope's slash escaped as npm escapes it.
func TestNpmServedReadsTheAddressAnInstallReads(test *testing.T) {
	test.Parallel()
	for name, want := range map[string]string{
		"@system-inc/adamic":           "https://registry.npmjs.org/@system-inc%2fadamic",
		"@system-inc/adamic-linux-x64": "https://registry.npmjs.org/@system-inc%2fadamic-linux-x64",
		"adamic":                       "https://registry.npmjs.org/adamic",
	} {
		if got := npmDocumentAddress(name); got != want {
			test.Errorf("%s is read at %s, want %s", name, got, want)
		}
	}
}

// The command exits 0 once every package is served, 1 past the bound naming each unserved, and 2 for arguments it
// can't read, before it reads the registry, so a mistyped call never reads as a registry that lags.
func TestNpmServedExitsByWhatItFound(test *testing.T) {
	test.Parallel()
	served := map[string][]npmFakeDocument{"adamic": {npmHolds("0.7.4380")}}
	for _, example := range []struct {
		name      string
		arguments []string
		install   map[string][]npmFakeDocument
		exitCode  int
		says      string
	}{
		{"served", []string{"--version", "0.7.4380", "adamic"}, served, 0, "serves all 1 packages at 0.7.4380"},
		{"unserved", []string{"--version", "0.7.4380", "--bound", "1m", "adamic"}, nil, 1,
			"adamic (its install document is not found)"},
		{"no version", []string{"adamic"}, served, refusedExitCode, "usage: steward npm-served"},
		{"no package", []string{"--version", "0.7.4380"}, served, refusedExitCode, "usage: steward npm-served"},
		{"a flag it doesn't take", []string{"--version", "0.7.4380", "--forever", "adamic"}, served,
			refusedExitCode, "flag provided but not defined"},
		{"no interval", []string{"--version", "0.7.4380", "--interval", "0s", "adamic"}, served, refusedExitCode,
			"an interval above zero"},
	} {
		registry := &npmFakeRegistry{test: test, full: served, install: example.install}
		var standardOutput bytes.Buffer
		var standardError bytes.Buffer
		environment := steward.Environment{StandardOutput: &standardOutput, StandardError: &standardError}
		exitCode := npmServed(example.arguments, environment, registry.poll(0, 0))
		said := standardOutput.String() + standardError.String()
		if exitCode != example.exitCode || !strings.Contains(said, example.says) {
			test.Errorf("%s: exit %d saying %q, want exit %d saying %q", example.name, exitCode, said,
				example.exitCode, example.says)
		}
		if example.exitCode == refusedExitCode && registry.polls+len(registry.unserved) != 0 {
			test.Errorf("%s: a refused call waited on the registry", example.name)
		}
	}
}

// The release workflow launches npm-served as `npm-served --version <version> --bound 10m --packages <a>,<b>`, and the
// library parses it by the command's declared flags (npmServedFlags), so the wait reads every package the comma list
// names, the scoped dispatcher among them: run through steward.Run with the project's own declaration, the call the
// workflow makes waits on both packages and ends once both are served. Mutant: --packages handed on unsplit, and the
// wait reads one package named "@system-inc/adamic,adamic", which the registry doesn't serve.
func TestNpmServedTakesTheWorkflowsPackagesFlag(test *testing.T) {
	test.Parallel()
	served := map[string][]npmFakeDocument{
		"@system-inc/adamic": {npmHolds("0.7.4380")},
		"adamic":             {npmHolds("0.7.4380")},
	}
	registry := &npmFakeRegistry{test: test, full: served, install: served}
	commands := projectCommands(realProjectCommandTools)
	for index := range commands {
		if commands[index].Name == npmServedCommand {
			commands[index].Run = exiting(npmServedFlags, nil, npmServedPackages(
				func(arguments []string, environment steward.Environment) int {
					return npmServed(arguments, environment, registry.poll(0, 0))
				},
			))
		}
	}
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	arguments := []string{npmServedCommand, "--version", "0.7.4380", "--bound", "10m", "--packages",
		"@system-inc/adamic,adamic"}
	exitCode := steward.Run(steward.Project{Name: "adamic", Commands: commands}, arguments, steward.Environment{
		StandardOutput: &standardOutput,
		StandardError:  &standardError,
		Now:            time.Now,
	})
	said := standardOutput.String() + standardError.String()
	if exitCode != 0 || !strings.Contains(said, "serves all 2 packages at 0.7.4380") {
		test.Errorf("npm-served as the workflow launches it exited %d saying %q, want 0 and both packages served",
			exitCode, said)
	}
}
