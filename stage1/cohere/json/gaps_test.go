package json

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native_runtime"
)

func TestDocumentedStageZeroGaps(test *testing.T) {
	test.Parallel()
	for _, gap := range []struct {
		file, message, output string
		arguments             []string
	}{
		{"repeatInTry.ts", "a try around repeat", "xxx\n", []string{"a", "b", "c"}},
	} {
		test.Run(gap.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("gaps", gap.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			_, lowerError := lower.Lower(context.Background(), loaded)
			if lowerError == nil || !strings.Contains(lowerError.Error(), gap.message) {
				test.Fatalf("gap changed: %v; update GAPS.md", lowerError)
			}
			result := onNode(test, path, gap.arguments...)
			if result.exitCode != 0 || len(result.stderr) != 0 || string(result.stdout) != gap.output {
				test.Fatalf("Node: %+v", result)
			}
			test.Logf("%s; Node %q", lowerError, gap.output)
		})
	}
}

// emptyFallback.ts lowers on compiler/area-stack (views slice 1): the untyped [] fallback is no
// longer an array of never. It is held to Node on native ASan/UBSan, the JavaScript backend and
// the leak check. The port's checked panic fallback still stands; retiring it is cohere's change.
func TestClosedEmptyFallbackGap(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join("gaps", "emptyFallback.ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program := lowered(test, path)
	binary := filepath.Join(gapPortProduct(test, "emptyFallback.ts", native_runtime.Options{Sanitize: true}), "port")
	nativeRun := sanitizedRun(test, binary)
	for _, side := range []struct {
		name   string
		result run
	}{
		{"native", nativeRun}, {"Node", onNode(test, path)}, {"JavaScript backend", onJavaScriptBackend(test, program)},
	} {
		if side.result.exitCode != 0 || len(side.result.stderr) != 0 || string(side.result.stdout) != "0\n" {
			test.Fatalf("%s: %d %q %s", side.name, side.result.exitCode, side.result.stdout, side.result.stderr)
		}
	}
	if report := leaks(test, program, binary); report != "" {
		test.Fatal(report)
	}
}

func TestClosedMultiplePushGap(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join("gaps", "multiplePush.ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program := lowered(test, path)
	binary := filepath.Join(gapPortProduct(test, "multiplePush.ts", native_runtime.Options{Sanitize: true}), "port")
	nativeRun := sanitizedRun(test, binary)
	for _, side := range []struct {
		name   string
		result run
	}{
		{"native", nativeRun}, {"Node", onNode(test, path)}, {"JavaScript backend", onJavaScriptBackend(test, program)},
	} {
		if side.result.exitCode != 0 || len(side.result.stderr) != 0 || string(side.result.stdout) != "a,b\n" {
			test.Fatalf("%s: %d %q %s", side.name, side.result.exitCode, side.result.stdout, side.result.stderr)
		}
	}
	if report := leaks(test, program, binary); report != "" {
		test.Fatal(report)
	}
}
