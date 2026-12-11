package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

var unhandledRejectionFixtures = []struct {
	name, stdout, message string
}{
	{"handled_later", "handled\n", ""},
}

func unhandledRejectionPath(name string) string {
	return "go/tests/oracle/testdata/unhandled_rejection/" + name + ".a"
}

func init() {
	// Keep the handled-later agreement and its ordinary count record. The old
	// void views are exact refusal pins; go/compiler/native holds the runtime harness.
	for _, fixture := range unhandledRejectionFixtures {
		path := unhandledRejectionPath(fixture.name)
		additionalFixtureCounts = append(
			additionalFixtureCounts,
			countCase{path, func(test *testing.T) (string, func() string) {
				return counted(test, path, false, nil, false, false)
			}},
		)
	}
}

// Omitting await's handled bit reds
// TestUnhandledRejectionAgreesWithNode/handled_later/sanitized. The checkpoint
// and retain mutants now red go/compiler/native's TestAsyncUnhandledRejections
// unhandled/sanitized and chained/sanitized cases, with a sanitizer failure for
// the dropped retain in unhandled/sanitized.
func TestUnhandledRejectionAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, fixture := range unhandledRejectionFixtures {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, unhandledRejectionPath(fixture.name)))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{stdout: []byte(fixture.stdout)}
			if fixture.message != "" {
				want.exitCode = 70
				want.stderr = []byte("adamic: panic: Error: " + fixture.message + "\n")
			}
			truth := onNode(test, path)
			if difference := disagreement(want, truth); difference != "" {
				test.Fatalf(
					"source Node: %s: exit %d stdout %q stderr %q",
					difference,
					truth.exitCode,
					truth.stdout,
					truth.stderr,
				)
			}
			for _, backend := range []string{"sanitized", "release", "javascript"} {
				test.Run(backend, func(test *testing.T) {
					test.Parallel()
					var got run
					switch backend {
					case "sanitized":
						var binary string
						got, binary = natively(test, program)
						if want.exitCode == 0 {
							if report := leaks(test, program, binary); report != "" {
								test.Fatal(report)
							}
						}
					case "release":
						got = released(test, program)
					case "javascript":
						got = onJavaScriptBackend(test, program)
					}
					if difference := disagreement(truth, got); difference != "" {
						test.Fatalf("%s: exit %d stdout %q stderr %q", difference, got.exitCode, got.stdout, got.stderr)
					}
				})
			}
		})
	}
}

var unhandledRejectionRefusals = []struct {
	name, stdout, message, location string
}{
	{"void_view", "", "rejected", "unhandled_void_view.a:6:25"},
	{"chained", "", "chained", "unhandled_chained.a:9:25"},
	{"timer", "timer\n", "timer rejection", "unhandled_timer.a:7:25"},
	{"two", "", "first", "unhandled_two.a:6:40"},
}

func unhandledRejectionRefusedPath(name string) string {
	return "go/tests/oracle/testdata/async_review/refused/unhandled_" + name + ".a"
}

func init() {
	for _, fixture := range unhandledRejectionRefusals {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{unhandledRejectionRefusedPath(fixture.name), false, false})
	}
}

// Preserve the original source programs and Node's outputs after :355 refuses
// their promise-returning function seen through a void view (#8j8ecw0).
func TestUnhandledRejectionRefused(test *testing.T) {
	test.Parallel()
	for _, fixture := range unhandledRejectionRefusals {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, unhandledRejectionRefusedPath(fixture.name)),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			want := run{
				stdout:   []byte(fixture.stdout),
				stderr:   []byte("adamic: panic: Error: " + fixture.message + "\n"),
				exitCode: 70,
			}
			if difference := disagreement(want, truth); difference != "" {
				test.Fatalf("Node witness: %s: %+v", difference, truth)
			}
			_, loweredError := lowered(test, path)
			var refused *lower.Refused
			const what = "an unawaited async task: a Promise<void> at the initializer site through () seen as void, a type that names no Promise, so whoever holds it drops the task"
			const fix = "await the task inside a function that returns void, or keep the Promise in the type it's seen as"
			if !errors.As(loweredError, &refused) ||
				refused.What != what ||
				refused.Fix != fix ||
				!strings.HasSuffix(refused.Where, fixture.location) {
				test.Fatalf("want exact :355 refusal at %s: %v", fixture.location, loweredError)
			}
			test.Log(loweredError)
		})
	}
}
