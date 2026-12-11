package oracle

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestSortOptionalComparator(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		file       string
		nodeStdout string
	}{
		{"present.ts", "receiver\ncomparator\n3,2,1\n"},
		{"absent.ts", "before sort\n1,2,3\n"},
		{"tosorted.ts", "3,2,1\na,b,c\n"},
		{"written.ts", ""},
		{"notfunction.ts", ""},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("testdata", "sort_optional_comparator", probe.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			switch probe.file {
			case "written.ts":
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) || refused.What != "sort without a comparator" {
					test.Fatalf("expected sort without a comparator refusal, got %v", loweredError)
				}
				return
			case "notfunction.ts":
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) || notYet.What != "a comparator that isn't a function" {
					test.Fatalf("expected comparator NotYet, got %v", loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("lowering: %v", loweredError)
			}
			node := onNode(test, path)
			if diff := disagreement(run{stdout: []byte(probe.nodeStdout)}, node); diff != "" {
				test.Fatalf("Node: %s", diff)
			}
			want := node
			if probe.file == "absent.ts" {
				want = run{
					stdout:   []byte("before sort\n"),
					stderr:   []byte("adamic: panic: sort without a comparator isn't built yet (#v48gxes)\n"),
					exitCode: 70,
				}
			}
			native, binary := natively(test, program)
			for _, backend := range []struct {
				name   string
				result run
			}{
				{"sanitized native", native},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				got := backend.result
				if got.exitCode != want.exitCode ||
					!bytes.Equal(got.stdout, want.stdout) ||
					!bytes.Equal(got.stderr, want.stderr) {
					test.Errorf("%s: got exit %d, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q",
						backend.name, got.exitCode, got.stdout, got.stderr, want.exitCode, want.stdout, want.stderr)
				}
			}
			if probe.file != "absent.ts" {
				if report := leaks(test, program, binary); report != "" {
					test.Error(report)
				}
			}
		})
	}
}
