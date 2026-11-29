package oracle

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/lower"
)

func TestSortOptionalComparator(t *testing.T) {
	t.Parallel()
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
		t.Run(probe.file, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join("testdata", "sort_optional_comparator", probe.file))
			if err != nil {
				t.Fatal(err)
			}
			program, err := lowered(t, path)
			switch probe.file {
			case "written.ts":
				var refused *lower.Refused
				if !errors.As(err, &refused) || refused.What != "sort without a comparator" {
					t.Fatalf("expected sort without a comparator refusal, got %v", err)
				}
				return
			case "notfunction.ts":
				var notYet *lower.NotYet
				if !errors.As(err, &notYet) || notYet.What != "a comparator that isn't a function" {
					t.Fatalf("expected comparator NotYet, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("lowering: %v", err)
			}
			node := onNode(t, path)
			if diff := disagreement(run{stdout: []byte(probe.nodeStdout)}, node); diff != "" {
				t.Fatalf("Node: %s", diff)
			}
			want := node
			if probe.file == "absent.ts" {
				want = run{
					stdout:   []byte("before sort\n"),
					stderr:   []byte("adamic: panic: sort without a comparator isn't built yet (#v48gxes)\n"),
					exitCode: 70,
				}
			}
			native, binary := natively(t, program)
			for _, backend := range []struct {
				name   string
				result run
			}{
				{"sanitized native", native},
				{"JavaScript", onJavaScriptBackend(t, program)},
			} {
				got := backend.result
				if got.exitCode != want.exitCode || !bytes.Equal(got.stdout, want.stdout) || !bytes.Equal(got.stderr, want.stderr) {
					t.Errorf("%s: got exit %d, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q",
						backend.name, got.exitCode, got.stdout, got.stderr, want.exitCode, want.stdout, want.stderr)
				}
			}
			if probe.file != "absent.ts" {
				if report := leaks(t, program, binary); report != "" {
					t.Error(report)
				}
			}
		})
	}
}
