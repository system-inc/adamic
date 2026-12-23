package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// pushChecked is what push-check.sh said and ended with, over a repository of the test's own.
type pushChecked struct {
	said, code, main string
}

// checkPush runs push-check.sh at a merge of a change into main, or at the change alone where merged is "no". A go of
// the test's own answers for steward, ending with steward's code, and for the wide_packages test, ending with wide's.
// All the shell runs is written here, so the build floor can read it (go/command/steward/unit_key/wide_packages).
func checkPush(test *testing.T, merged, steward, wide string) pushChecked {
	test.Helper()
	scripts, absolutePathError := filepath.Abs(".")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	command := toolchain.Command("bash", "-c", `
mkdir -p "$TMPDIR" tree/go/setup && cd tree || exit 90
cp "$SCRIPTS/push-check.sh" "$SCRIPTS/steps-before-tests.sh" go/setup/ || exit 90
echo 'sandboxed_repositories() { :; }' > go/setup/sandboxed-job.sh
git init -q -b main && git add -A && git commit -q -m start || exit 90
git checkout -q -b change && echo change > change && git add -A && git commit -q -m change || exit 90
git checkout -q main && echo main > main && git add -A && git commit -q -m main || exit 90
echo "main=$(git rev-parse main)"
git checkout -q --detach change || exit 90
[ "$MERGED" = no ] || { git checkout -q --detach main && git merge -q --no-ff -m merge change; } || exit 90
go() {
	case "$1" in
		tool)
			echo "asked $* on $STEWARD_BASE_COMMIT"
			echo "Plan Passed 0.1s"
			echo "LightTests: not run: go/heavy, needs a product"
			echo "steward-report: r 1/1 e30="
			return "$STEWARD"
			;;
		test) return "$WIDE" ;;
	esac
}
python3() { :; }
export -f go python3
bash go/setup/push-check.sh
echo "ended=$?"
`)
	command.Dir = directory
	command.Env = append(os.Environ(), "SCRIPTS="+scripts, "TMPDIR="+filepath.Join(directory, "tmp"),
		"MERGED="+merged, "STEWARD="+steward, "WIDE="+wide, "HOME="+directory,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@localhost",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@localhost")
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("the check couldn't be set up: %v\n%s", combinedOutputError, output)
	}
	checked := pushChecked{said: string(output)}
	for _, line := range strings.Split(checked.said, "\n") {
		if code, found := strings.CutPrefix(line, "ended="); found {
			checked.code = code
		}
		if main, found := strings.CutPrefix(line, "main="); found {
			checked.main = main
		}
	}
	return checked
}

// TestPushCheckLeavesStewardsReportInTheLog holds what Loom reads a push's answer from: one report, whole, and the
// steps asked against main's side of the merge.
func TestPushCheckLeavesStewardsReportInTheLog(test *testing.T) {
	test.Parallel()
	checked := checkPush(test, "yes", "0", "0")
	if checked.code != "0" {
		test.Fatalf("a push whose steps pass ended with %s:\n%s", checked.code, checked.said)
	}
	if reports := strings.Count(checked.said, "steward-report: r 1/1 e30=\n"); reports != 1 {
		test.Fatalf("the log holds steward's report %d times, and it has to be there once:\n%s", reports, checked.said)
	}
	if !strings.Contains(checked.said, "asked tool steward verify --step Plan ") ||
		!strings.Contains(checked.said, " on "+checked.main+"\n") {
		test.Fatalf("the steps weren't asked against main's side, %s:\n%s", checked.main, checked.said)
	}
}

// TestPushCheckNamesWhatItDidntRunLast holds that the tests left to a merge are said after all else but the check's
// end.
func TestPushCheckNamesWhatItDidntRunLast(test *testing.T) {
	test.Parallel()
	checked := checkPush(test, "yes", "0", "0")
	if !strings.HasSuffix(checked.said, "\n== tests not run here, which a merge runs\ngo/heavy, needs a product\n"+
		"push-check: exit 0\nended=0\n") {
		test.Fatalf("the check doesn't end with what it didn't run:\n%s", checked.said)
	}
}

// TestPushCheckEndsWithStewardsCode holds that a step no machine could judge isn't told as a red one.
func TestPushCheckEndsWithStewardsCode(test *testing.T) {
	test.Parallel()
	for _, wide := range []string{"0", "1"} {
		if checked := checkPush(test, "yes", "75", wide); checked.code != "75" {
			test.Errorf("steward ended with 75, wide_packages with %s, and the check with %s:\n%s",
				wide, checked.code, checked.said)
		}
	}
}

// TestPushCheckFailsOnAStartTheFloorCantRead holds that the one test steward has no step for counts too.
func TestPushCheckFailsOnAStartTheFloorCantRead(test *testing.T) {
	test.Parallel()
	if checked := checkPush(test, "yes", "0", "1"); checked.code != "1" {
		test.Fatalf("wide_packages failed and the check ended with %s:\n%s", checked.code, checked.said)
	}
}

// TestPushCheckRefusesACommitThatIsntAMerge holds that a change alone, whose parent is no side of main, asks nothing.
func TestPushCheckRefusesACommitThatIsntAMerge(test *testing.T) {
	test.Parallel()
	checked := checkPush(test, "no", "0", "0")
	if checked.code != "3" || strings.Contains(checked.said, "asked ") {
		test.Fatalf("a commit that isn't a merge ended with %s:\n%s", checked.code, checked.said)
	}
}
