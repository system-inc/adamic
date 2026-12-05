package oracle

import (
	"path/filepath"
	"testing"
)

func TestRecordBoxedKeysAgainstNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"115-string-number-key", "p2-number-spellings", "p3-once", "p10-literal-arms",
		"extra-loop", "extra-returned-key", "extra-coalesce",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("testdata", "record_boxed_keys", name+".ts"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 {
				test.Fatalf("Node stopped: %+v", truth)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			native, binary := natively(test, program)
			for backend, got := range map[string]run{
				"javascript": onJavaScriptBackend(test, program),
				"native":     native,
			} {
				if why := disagreement(truth, got); why != "" {
					test.Errorf("%s: %s: Node %+v, Adamic %+v", backend, why, truth, got)
				}
			}
			if leaked := leaks(test, program, binary); leaked != "" {
				test.Error(leaked)
			}
		})
	}
}

func TestRecordBoxedKeyPrototypeMiss(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"p4-prototype-miss", "p4-unboxed-twin"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("testdata", "record_boxed_keys", name+".ts"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != "function\n" {
				test.Fatalf("Node prototype baseline: %+v", truth)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			native, _ := natively(test, program)
			for backend, got := range map[string]run{
				"javascript": onJavaScriptBackend(test, program),
				"native":     native,
			} {
				const message = "adamic: panic: record member 'toString' is missing; records hold own keys only\n"
				if got.exitCode != 70 || len(got.stdout) != 0 || string(got.stderr) != message {
					test.Errorf("%s: expected the record prototype miss, got %+v", backend, got)
				}
			}
		})
	}
}

func TestRecordBoxedKeyNarrowedAwayStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, output string }{
		{"s01-narrowed-local", "via undefined\n"},
		{"s02-narrowed-field", "via undefined\n"},
		{"s03-narrowed-boolean", "via true\n"},
		{"s04-narrowed-null", "via null\n"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("testdata", "record_boxed_keys", probe.name+".ts"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if node := onNode(test, path); disagreement(run{stdout: []byte(probe.output)}, node) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{exitCode: 70, stderr: []byte(
				"adamic: panic: union member where the checker narrowed it away: a call since the narrowing put it back\n",
			)}
			native, _ := natively(test, program)
			for backend, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"JavaScript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(want, got); difference != "" {
					test.Errorf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						backend,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
}
