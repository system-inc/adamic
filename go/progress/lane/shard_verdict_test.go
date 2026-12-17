package lane

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// A shard that fails says its status and counts on the first line, each error on a line of its own, and then each
// failed test's title and error text from the report's failure_text, so a red that never recurs still says why it
// failed. A shard that passes with the manifest's counts is no error. test_shards.py's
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
		"{Pass:307 Fail:0 Skip:0}\n    counts: expected {'pass': 307, 'fail': 0, 'skip': 0}, observed " +
		"{'pass': 306, 'fail': 1, 'skip': 0}\n"
	if !strings.HasPrefix(verdict, first) {
		test.Errorf("the verdict opens %q, want the status and counts line, then the error's, %q", verdict, first)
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

// A shard that fails exits 1, and the run is said through its report's verdict, each error and each line of a failed
// test's error text on a line of its own, never through shard.py's one JSON line of stdout: a steward report cuts each
// line of a failure at 400 characters, and J-dcpzd7t's one line was cut inside its second error, so the failed test's
// error never showed. A line longer than verdictLineWidth goes on over the next, so no line of the failure, go test's
// file and line before its first and its indent of 8 before the rest, is past 400 characters, and every word of a
// planted error 900 characters long and an error text line 700 long is still there. A run that left no report says its
// stdout and stderr as before. Mutant: the run said through its stdout, or the verdict back on one line, and the test
// goes red on a line past 400.
func TestShardOutcomeSaysEachErrorOnALineOfItsOwn(test *testing.T) {
	test.Parallel()
	expect := counts{Pass: 307}
	title := "unittests:: tsbuildWatch:: watchMode:: publicAPI:: Public API with custom transformers"
	longError := "failure titles: expected [], observed ['" + title + "'] "
	longError += strings.Repeat("abcdefghij", 90)[:900-len(longError)]
	stackLine := "AssertionError: " + strings.Repeat("0123456789", 70)[:700-len("AssertionError: ")]
	planted := map[string]any{
		"name":   "stage3-lane-file-099",
		"status": "fail",
		"counts": counts{Pass: 306, Fail: 1},
		"errors": []string{
			"counts: expected {'pass': 307, 'fail': 0, 'skip': 0}, observed {'pass': 306, 'fail': 1, 'skip': 0}",
			longError,
		},
		"failure_text": []failureText{{Title: title, Error: stackLine + "\n    at verify (publicApi.ts:41:9)"}},
	}
	data, marshalError := json.Marshal(planted)
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	stdout := []byte(`{"name": "stage3-lane-file-099", "status": "fail", "errors": ["` + longError + `"]}` + "\n")
	outcomeError := shardOutcome(
		"stage3-lane-file-099",
		expect,
		errors.New("exit status 1"),
		stdout,
		nil,
		data,
		nil,
	)
	if outcomeError == nil {
		test.Fatal("a shard that exited 1 with a failed report reads nil")
	}
	// As runManifestShard says it, under go test's file and line on the first line and its indent of 8 on the rest.
	said := "/usr/bin/python3 -E -S -B go/progress/lane/shard.py stage3-lane-file-099 $STAGE3_RESULTS: " +
		outcomeError.Error()
	for index, line := range strings.Split(said, "\n") {
		width := len("        ") + utf8.RuneCountInString(line)
		if index == 0 {
			width = len("    shards_generated_test.go:554: ") + utf8.RuneCountInString(line)
		}
		if width > 400 {
			test.Errorf("line %d of the failure is %d characters, past the 400 a steward report keeps: %q",
				index, width, line)
		}
	}
	for _, kept := range []string{
		"exit status 1\nstage3-lane-file-099: fail with {Pass:306 Fail:1 Skip:0}, where the manifest expects " +
			"{Pass:307 Fail:0 Skip:0}\n    counts: expected",
		"\n    " + longError[:320] + "\n    " + longError[320:640] + "\n    " + longError[640:] + "\n",
		"\n" + title + ":\n    " + stackLine[:320] + "\n    " + stackLine[320:640] + "\n    " + stackLine[640:] +
			"\n        at verify (publicApi.ts:41:9)",
	} {
		if !strings.Contains(said, kept) {
			test.Errorf("the failure %q lacks %q", said, kept)
		}
	}
	if strings.Contains(said, `"status": "fail"`) {
		test.Errorf("the failure %q says shard.py's stdout, where its report's verdict reads", said)
	}

	noReport := shardOutcome(
		"stage3-lane-file-099",
		expect,
		errors.New("exit status 1"),
		[]byte("stdout\n"),
		[]byte("Traceback\n"),
		nil,
		errors.New("no report.json"),
	)
	if noReport == nil || noReport.Error() != "exit status 1\nstdout\nTraceback\n" {
		test.Errorf("a run that left no report reads %v, want its exit, stdout and stderr", noReport)
	}
}
