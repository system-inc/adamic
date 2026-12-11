package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

// Keep this TypeScript generator fixture on the standard runtime-count ledger.
func init() {
	const path = "go/tests/oracle/testdata/generators/yield_result_unwrap.ts"
	additionalFixtureCounts = append(additionalFixtureCounts, countCase{
		path,
		func(test *testing.T) (string, func() string) { return counted(test, path, false, nil, false, false) },
	})
}

// The named and in-place generators yield the same items. Compare the whole
// source with Node on each backend, including `WASI` when explicitly enabled.
func TestYieldResultUnwrapAgrees(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/generators/yield_result_unwrap.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if diff := disagreement(run{stdout: []byte("x\nx\n")}, truth); diff != "" {
		test.Fatal(diff)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	for _, backend := range []string{"native", "sanitized", "javascript", "wasi"} {
		test.Run(backend, func(test *testing.T) {
			test.Parallel()
			var got run
			switch backend {
			case "native":
				got = released(test, program)
			case "sanitized":
				got, _ = natively(test, program)
			case "javascript":
				got = onJavaScriptBackend(test, program)
			case "wasi":
				if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
					test.Skip("set ADAMIC_ORACLE_WASI=1")
				}
				got = onWasi(test, native.C(program))
			}
			if diff := disagreement(truth, got); diff != "" {
				test.Fatal(diff)
			}
		})
	}
}

func TestYieldResultUnwrapRefused(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/yield_result_unwrap_refused/hazard.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if diff := disagreement(run{stdout: []byte("true\n")}, truth); diff != "" {
		test.Fatal(diff)
	}
	_, loweredError := lowered(test, path)
	var gap *lower.NotYet
	want := path +
		":35:9: stage 0 can't lower a Map or Set interface implemented by a value that isn't a Map or Set yet"
	if !errors.As(loweredError, &gap) || loweredError.Error() != want {
		test.Fatalf("want %s, got %v", want, loweredError)
	}
}

// own_symbol declares its own IteratorYieldResult, which gets the ordinary walk rather than the bundled
// lib's unwrap. Its pair reaches a Map past container_fit.go's depth and grows no generic on its path, so
// since #rt5evf5 head 2 the walk follows it to its end, a real Map where a ReadonlyMap is held, and it lowers
// (it stopped at the depth bound before). Mutant: the gate stopping every generic pair past the depth that
// can reach a map stops it again.
func TestYieldResultUnwrapOwnSymbolAgrees(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/yield_result_unwrap_refused/own_symbol.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if diff := disagreement(run{stdout: []byte("1\n")}, truth); diff != "" {
		test.Fatal(diff)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	sanitized, _ := natively(test, program)
	for backend, got := range map[string]run{
		"sanitized":  sanitized,
		"native":     released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if diff := disagreement(truth, got); diff != "" {
			test.Errorf("%s: %s", backend, diff)
		}
	}
}

// S holds IterableIterator<S>. It lowers today; keep its cycle handling bounded
// and compare its result rather than merely accepting any terminating outcome.
func TestYieldResultUnwrapRecursive(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/yield_result_unwrap_refused/recursive.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if diff := disagreement(run{stdout: []byte("1\n")}, truth); diff != "" {
		test.Fatal(diff)
	}
	started := time.Now()
	program, loweredError := lowered(test, path)
	test.Logf("recursive compile: %s", time.Since(started))
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if diff := disagreement(truth, onJavaScriptBackend(test, program)); diff != "" {
		test.Fatal(diff)
	}
}
