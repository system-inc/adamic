package admission_delta

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// compilerProductionDirectories are where a production Go file is the compiler's: what it admits or stops is decided
// there, so any change to one asks for the delta. go/compiler/native_runtime/ is the runtime's, outside them.
var compilerProductionDirectories = []string{
	"go/compiler/lower/",
	"go/compiler/ir/",
	"go/internal/flow/",
	"go/compiler/native/",
	"go/compiler/javascript/",
	"go/compiler/load/",
	"go/command/adamic/",
}

// refusalDirectories are where a production Go file can add a refusal the corpus may meet, outside the compiler's own
// directories too, since the oracle and the test harnesses refuse through it.
var refusalDirectories = []string{"go/compiler/", "go/internal/", "go/tests/oracle/", "go/tests/helpers/"}

// addedRefusal is an added line that adds a refusal: a `&Refused{` literal, a `.notYet(` call or a `refused(` call.
var addedRefusal = regexp.MustCompile(`&Refused\{|\.notYet\(|\brefused\(`)

// AdmissionDeltaAsked says the change gives the AdmissionDelta step work, as the step reads it: it adds, edits,
// deletes or moves a production Go file of the compiler (compilerProductionDirectories), at its base path or its
// candidate path, or adds a line that adds a refusal (addedRefusal) to a production Go file under go/compiler/,
// go/internal/, go/tests/oracle/ or go/tests/helpers/. The step ends Skipped when it doesn't, and the units listing
// leaves the step out. A diff that can't be read is an error, never a change with no work.
func AdmissionDeltaAsked(change gate.Change, changes []gate.ChangedPath) (bool, error) {
	if touchesCompilerProduction(changes) {
		return true, nil
	}
	return addsRefusal(change, changes)
}

// touchesCompilerProduction says a changed path, at either side, is a production Go file of the compiler.
func touchesCompilerProduction(changes []gate.ChangedPath) bool {
	for _, changed := range changes {
		for _, changedPath := range []string{changed.BasePath, changed.CandidatePath} {
			if productionGo(changedPath) && underAny(changedPath, compilerProductionDirectories) {
				return true
			}
		}
	}
	return false
}

// addsRefusal says the candidate adds a line that adds a refusal to one of its production Go files under
// refusalDirectories, read from git diff's added lines with no context.
func addsRefusal(change gate.Change, changes []gate.ChangedPath) (bool, error) {
	var paths []string
	for _, changed := range changes {
		if productionGo(changed.CandidatePath) && underAny(changed.CandidatePath, refusalDirectories) {
			paths = append(paths, changed.CandidatePath)
		}
	}
	if len(paths) == 0 {
		return false, nil
	}
	arguments := append([]string{"diff", "--no-color", "--no-ext-diff", "-U0", "-M", "-l0",
		change.Base + "..." + change.Candidate, "--"}, paths...)
	output, diffError := change.Git()(nil, arguments...)
	if diffError != nil {
		return false, fmt.Errorf("the lines %s adds can't be read: %w", change.Candidate, diffError)
	}
	for line := range strings.Lines(string(output)) {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") && addedRefusal.MatchString(line) {
			return true, nil
		}
	}
	return false, nil
}

// productionGo says a slash-separated path is a Go file that isn't a test.
func productionGo(slashPath string) bool {
	return strings.HasSuffix(slashPath, ".go") && !strings.HasSuffix(slashPath, "_test.go")
}

// underAny says a slash-separated path is under one of directories, each ending in a slash.
func underAny(slashPath string, directories []string) bool {
	for _, directory := range directories {
		if strings.HasPrefix(slashPath, directory) {
			return true
		}
	}
	return false
}
