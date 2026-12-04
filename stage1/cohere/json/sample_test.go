package json

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/gate_sample"
)

// The seat measured 888s for port agreement and 226s for upstream parity.
// ceil(888/30)=30 and ceil(226/30)=8; pin 32 and 8 respectively.
// These budget the corpus work, not compiler startup or mandatory fixed checks.
func sampledCorpusCases(test *testing.T, stride int) []textCase {
	test.Helper()
	cases := corpusCases(test)
	var names []string
	for _, item := range cases {
		if !strings.HasPrefix(item.Name, "generated/") {
			names = append(names, item.Name)
		}
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// This recorded upstream witness is a fixed check in both modes. Keeping it
	// also leaves the exact known-discrepancy report and its comparisons untouched.
	selection, selectError := gate_sample.Select(root, names, stride, "stage1/cohere/json/gaps/numeric-separators.json")
	if selectError != nil {
		test.Fatalf("%s: %v", test.Name(), selectError)
	}
	if !selection.Sample {
		return cases
	}
	test.Log(selection.Log(test.Name()))
	included := map[string]bool{}
	for _, name := range selection.Paths {
		included[name] = true
	}
	var result []textCase
	for _, item := range cases {
		if strings.HasPrefix(item.Name, "generated/") || included[item.Name] {
			result = append(result, item)
		}
	}
	return result
}
