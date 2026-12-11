package lower

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os/exec"
	"strings"
	"testing"
)

func TestDateIsoStringOtherMethodStopsByName(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, `console.log(new Date(0).toUTCString());`, ".ts")
	var missing *NotYet
	if !errors.As(lowerSourceAsError, &missing) ||
		missing.What != "toUTCString: Date methods other than getTime, valueOf and toISOString in the fs file host" {
		test.Fatalf("Date method boundary must retain named NotYet: %v", lowerSourceAsError)
	}
}

// A locale or local-timezone Date form is refused by ruling, naming the forms to write instead (#32e763w,
// Adamic on #bbssdcy, Nov 22: tsc's watch.ts:178 toLocaleTimeString). A UTC form stays NotYet above.
// Ruling: Adamic.md#modules.host-specifics.
func TestDateLocaleFormIsRefused(test *testing.T) {
	test.Parallel()
	for _, method := range []string{
		"toLocaleTimeString",
		"toLocaleDateString",
		"getHours",
		"getTimezoneOffset",
		"toString",
	} {
		_, lowerSourceAsError := lowerSourceAs(
			test,
			"const date = new Date(0);\nconsole.log(`${date."+method+"()}`);\n",
			".ts",
		)
		var refused *Refused
		want := "Adamic 0.1 refuses " +
			method +
			", a locale or local-timezone Date form; Adamic keeps time in UTC and ISO forms: read getTime(), valueOf() or toISOString() and build the text from those"
		if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
			test.Fatalf("%s: want the refusal ending %q, got %v", method, want, lowerSourceAsError)
		}
	}
}

func TestDateIsoStringTscShapeLowers(test *testing.T) {
	test.Parallel()
	if _, lowerSourceAsError := lowerSourceAs(
		test,
		`console.log((new Date()).toISOString().replace(/:/g, "-"));`,
		".ts",
	); lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
}

func dateIsoStringMethodMutant(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"date-iso-method-lower.test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "go/compiler/lower/lowering_library_node_fs_file.go",
			Before: `if symbol.Name() != "getTime" && symbol.Name() != "valueOf" && symbol.Name() != "toISOString" {`,
			After:  `if false {`,
		}},
	)
}
func TestProduct_DateIsoStringMethodMutant(test *testing.T) {
	test.Parallel()
	dateIsoStringMethodMutant(test)
}
func TestDateIsoStringMethodMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := dateIsoStringMethodMutant(test)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), exec.CommandContext(
		test.Context(),
		binary,
		"-test.run",
		"^TestDateIsoStringOtherMethodStopsByName$",
		"-test.count=1",
		"-test.v",
	))
	var exited *exec.ExitError
	if !errors.As(captureError, &exited) ||
		exited.ExitCode() != 1 ||
		!strings.Contains(string(stdout), "Date method boundary must retain named NotYet") {
		test.Fatalf("Date arm mutant must fail boundary pin: err=%v stdout=%s stderr=%s", captureError, stdout, stderr)
	}
	test.Logf("Date arm mutant caught: %s", stdout)
}
