package lower

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/childguard"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestDateISOStringOtherMethodStopsByName(test *testing.T) {
	test.Parallel()
	_, err := lowerSourceAs(test, `console.log(new Date(0).toUTCString());`, ".ts")
	var missing *NotYet
	if !errors.As(err, &missing) ||
		missing.What != "toUTCString: Date methods other than getTime, valueOf and toISOString in the fs file host" {
		test.Fatalf("Date method boundary must retain named NotYet: %v", err)
	}
}

// A locale or local-timezone Date form is refused by ruling, naming the forms to write instead (#32e763w,
// Adamic on #bbssdcy, Nov 22: tsc's watch.ts:178 toLocaleTimeString). A UTC form stays NotYet above.
func TestDateLocaleFormIsRefused(test *testing.T) {
	test.Parallel()
	for _, method := range []string{
		"toLocaleTimeString",
		"toLocaleDateString",
		"getHours",
		"getTimezoneOffset",
		"toString",
	} {
		_, err := lowerSourceAs(test, "const date = new Date(0);\nconsole.log(`${date."+method+"()}`);\n", ".ts")
		var refused *Refused
		want := "Adamic 0.1 refuses " +
			method +
			", a locale or local-timezone Date form; Adamic keeps time in UTC and ISO forms: read getTime(), valueOf() or toISOString() and build the text from those"
		if !errors.As(err, &refused) || !strings.HasSuffix(err.Error(), want) {
			test.Fatalf("%s: want the refusal ending %q, got %v", method, want, err)
		}
	}
}

func TestDateISOStringTscShapeLowers(test *testing.T) {
	test.Parallel()
	if _, err := lowerSourceAs(test, `console.log((new Date()).toISOString().replace(/:/g, "-"));`, ".ts"); err != nil {
		test.Fatal(err)
	}
}

func dateISOStringMethodMutant(test *testing.T) string {
	test.Helper()
	return buildcache.GoTestMutated(
		test,
		"",
		"date-iso-method-lower.test",
		"./internal/lower",
		nil,
		[]buildcache.Mutation{{
			File:   "internal/lower/library_node_fs_file.go",
			Before: `if symbol.Name != "getTime" && symbol.Name != "valueOf" && symbol.Name != "toISOString" {`,
			After:  `if false {`,
		}},
	)
}
func TestProduct_DateISOStringMethodMutant(test *testing.T) {
	test.Parallel()
	dateISOStringMethodMutant(test)
}
func TestDateISOStringMethodMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := dateISOStringMethodMutant(test)
	ctx, cancel := context.WithTimeout(test.Context(), 5*time.Minute)
	defer cancel()
	stdout, stderr, err := childguard.Capture(ctx, exec.CommandContext(
		ctx,
		binary,
		"-test.run",
		"^TestDateISOStringOtherMethodStopsByName$",
		"-test.count=1",
		"-test.v",
	))
	var exited *exec.ExitError
	if !errors.As(err, &exited) ||
		exited.ExitCode() != 1 ||
		!strings.Contains(string(stdout), "Date method boundary must retain named NotYet") {
		test.Fatalf("Date arm mutant must fail boundary pin: err=%v stdout=%s stderr=%s", err, stdout, stderr)
	}
	test.Logf("Date arm mutant caught: %s", stdout)
}
