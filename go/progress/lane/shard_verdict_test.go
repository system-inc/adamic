package lane

import (
	"encoding/json"
	"strings"
	"testing"
)

// A shard that fails says so as it always has, its status, counts and errors on the first line, and then each failed
// test's title and error text from the report's failure_text, so a red that never recurs still says why it failed. A
// shard that passes with the manifest's counts is no error. test_shards.py's
// test_failed_case_reports_its_error_text_bounded holds that shard.py writes failure_text for a case that fails.
// Mutant: the failure text dropped from the verdict.
func TestShardVerdictPrintsEachFailedTestsErrorText(test *testing.T) {
	test.Parallel()
	expect := counts{Pass: 307}
	title := "unittests:: tsbuildWatch:: watchMode:: publicAPI:: Public API with custom transformers"
	planted := map[string]any{
		"name":   "stage3-lane-file-099",
		"status": "fail",
		"counts": counts{Pass: 306, Fail: 1},
		"errors": []string{"counts: expected {'pass': 307, 'fail': 0, 'skip': 0}, observed " +
			"{'pass': 306, 'fail': 1, 'skip': 0}"},
		"failed_tests": []string{title},
		"failure_text": []failureText{{
			Title: title,
			Error: "AssertionError: the watcher's second build never came\n    at verify (publicApi.ts:41:9)",
		}},
	}
	data, marshalError := json.Marshal(planted)
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	verdictError := shardVerdict("stage3-lane-file-099", data, expect)
	if verdictError == nil {
		test.Fatal("a failed shard's verdict is nil")
	}
	verdict := verdictError.Error()
	first := "stage3-lane-file-099: fail with {Pass:306 Fail:1 Skip:0}, where the manifest expects " +
		"{Pass:307 Fail:0 Skip:0}: [counts: expected {'pass': 307, 'fail': 0, 'skip': 0}, observed " +
		"{'pass': 306, 'fail': 1, 'skip': 0}]"
	if !strings.HasPrefix(verdict, first+"\n") {
		test.Errorf("the verdict opens %q, want the status, counts and errors line %q", verdict, first)
	}
	for _, said := range []string{
		"\n" + title + ":\n",
		"\n    AssertionError: the watcher's second build never came\n        at verify (publicApi.ts:41:9)",
	} {
		if !strings.Contains(verdict, said) {
			test.Errorf("the verdict %q lacks the failed test's %q", verdict, said)
		}
	}

	planted["status"], planted["counts"], planted["errors"], planted["failure_text"] = "pass", expect, []string{}, nil
	passed, marshalError := json.Marshal(planted)
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	if passedError := shardVerdict("stage3-lane-file-099", passed, expect); passedError != nil {
		test.Errorf("a shard that passed with the manifest's counts reads %v, want nil", passedError)
	}
}
