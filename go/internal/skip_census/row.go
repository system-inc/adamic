// Package skip_census keeps a skipped test from reading green: every test a run of the suite skipped is classed by a
// row of the census, or the run is red. A skip a later pass of the same test covers needs no row.
//
// A row names the skip it classes by the test file it lives in, the top-level tests that reach it (its callers) and
// its message, and says its class: required-input (the run lacked what it needs, which is red too, naming the input),
// measurement, not-applicable or opt-in-lane (each a skip that leaves no hole, its provision saying why), or pending
// (a skip that waits on a branch, red once that branch is on main). A not-applicable row may hold only beside sibling
// tests that pass in the same run, or only on some platforms. A rule row (packages and subtest) classes a helper's
// skip of any test's subtest of that name under its packages, when the skip says its message.
//
// The rows are held to what the run said alone, read from its go test events (Census): nothing scans the tree for the
// skips it holds, so a skip no run reaches needs no row, and a row no skip matches classes nothing.
package skip_census

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// The classes a row may say, as the census's rows spell them, and the verdict on a pending skip whose branch is
// still off main.
const (
	ClassRequiredInput = "required-input"
	ClassMeasurement   = "measurement"
	ClassNotApplicable = "not-applicable"
	ClassOptInLane     = "opt-in-lane"
	ClassPending       = "pending"
)

// awaitedBranch is a branch's name, as a pending row names the branch it awaits.
var awaitedBranch = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// Row is one skip the census classes, as its rows file holds it. File, Test, Id, Line, Condition, Reads, Callers,
// Message and the opt-in switches describe the skip where it stands in its test file; Class and Provides are what the
// census says of it.
type Row struct {
	File      string   `json:"file"`
	Test      string   `json:"test"`
	Id        string   `json:"id"`
	Line      int      `json:"line"`
	Condition string   `json:"condition"`
	Reads     []string `json:"reads"`
	Callers   []string `json:"callers"`
	Message   string   `json:"message"`
	Class     string   `json:"class"`
	Provides  string   `json:"provides"`
	OptInOn   []string `json:"opt_in_on,omitempty"`
	OptInOff  []string `json:"opt_in_off,omitempty"`
	// Awaits names the branch a pending skip waits on; its message says "awaits <branch>".
	Awaits string `json:"awaits,omitempty"`
	// Siblings name the top-level tests, in the skip's own package, that run the work this skip leaves to them. The
	// row holds only when every sibling has a pass in the same run.
	Siblings []string `json:"siblings,omitempty"`
	// Platforms are the `GOOS` values on which the skip is not-applicable. On a run on any other platform the skip
	// reads unknown.
	Platforms []string `json:"platforms,omitempty"`
	// Packages and Subtest make a rule row, for a skip in a helper every test of some packages reaches through a
	// subtest of its own: a skip of <any test>/<Subtest> in a package directory named here ("dir" exactly,
	// "dir/..." for dir and everything below), when the skip's output says the row's message.
	Packages []string `json:"packages,omitempty"`
	Subtest  string   `json:"subtest,omitempty"`
}

// Load reads a census's rows strictly: a list of rows with no field the census doesn't know and nothing after it,
// each row a declaration the census can hold (checkRows).
func Load(content []byte) ([]Row, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var rows []Row
	if decodeError := decoder.Decode(&rows); decodeError != nil {
		return nil, decodeError
	}
	if rows == nil {
		return nil, errors.New("it isn't a JSON list")
	}
	if _, trailingError := decoder.Token(); !errors.Is(trailingError, io.EOF) {
		return nil, errors.New("it holds more than one JSON value")
	}
	if rowsError := checkRows(rows); rowsError != nil {
		return nil, rowsError
	}
	return rows, nil
}

// checkRows holds each row to what a declaration must say: a file and Id no other row has, a class the census knows,
// a pending row's branch named in its message, a skip after an opt-in switch classed required-input unless it is a
// refused fixture's, a sibling or platform condition only on a not-applicable row, and a provision or rationale.
func checkRows(rows []Row) error {
	seen := map[string]bool{}
	for _, row := range rows {
		key := row.File + ":" + row.Id
		if seen[key] {
			return fmt.Errorf("duplicate declaration %s", key)
		}
		seen[key] = true
		switch row.Class {
		case ClassRequiredInput, ClassMeasurement, ClassNotApplicable, ClassOptInLane:
		case ClassPending:
			if pendingError := checkPending(row); pendingError != nil {
				return fmt.Errorf("%s: %w", key, pendingError)
			}
		default:
			return fmt.Errorf("invalid class for %s", key)
		}
		if len(row.OptInOn) > 0 && row.Class != ClassRequiredInput &&
			!(row.Class == ClassNotApplicable && refusedFixture(row)) {
			return fmt.Errorf("skip after opt-in %s (%s) must be required-input", key, strings.Join(row.OptInOn, ", "))
		}
		if conditional(row) && row.Class != ClassNotApplicable {
			return fmt.Errorf("a sibling or platform condition on %s needs class not-applicable", key)
		}
		if row.Provides == "" {
			return fmt.Errorf("missing provision or rationale for %s", key)
		}
	}
	return nil
}

// conditional says a row holds only under a sibling or platform condition. Such a row is not-applicable or nothing:
// the condition says why the skip leaves no hole, and every other class has its own reason.
func conditional(row Row) bool {
	return len(row.Siblings) > 0 || len(row.Platforms) > 0
}

// refusedFixture is a skip whose condition is the oracle fixture table's own declared refusal: the fixture is
// recorded as one lowering refuses, so its skip is not-applicable even inside an opt-in lane, never a missing input.
func refusedFixture(row Row) bool {
	return row.Condition == "!fixture.lowers"
}

// checkPending holds a pending row to its reason: it names the branch it awaits, and its skip message says so, as
// "awaits <branch>" or "dependency: <branch>".
func checkPending(row Row) error {
	if !awaitedBranch.MatchString(row.Awaits) {
		return errors.New("a pending skip names the branch it awaits")
	}
	literal, unquoteError := strconv.Unquote(row.Message)
	if unquoteError != nil {
		literal = row.Message
	}
	if !strings.Contains(literal, "awaits "+row.Awaits) && !strings.Contains(literal, "dependency: "+row.Awaits) {
		return fmt.Errorf("a pending skip's message says %q", "awaits "+row.Awaits)
	}
	return nil
}
