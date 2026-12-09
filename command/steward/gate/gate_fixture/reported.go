package gate_fixture

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Reported is the part of one report object a test reads: its type, and the fields of a Finding, a Failure, a
// StepEnded and an Event, each absent field its zero value or nil. Lines are a Finding's or a Failure's own lines.
type Reported struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Outcome string   `json:"outcome"`
	Reason  *string  `json:"reason"`
	File    *string  `json:"file"`
	Line    *uint64  `json:"line"`
	Rule    string   `json:"rule"`
	Message string   `json:"message"`
	Lines   []string `json:"lines"`
	Where   *string  `json:"where"`
	// Fields are an Event's fields by name, each as its JSON, a string, a number or a boolean, for the test to
	// decode as the event declares it.
	Fields map[string]json.RawMessage `json:"fields"`
}

// Place is a finding's file, and its line when it has one, then its rule: `path:line Rule`, "." for no file.
func (reported Reported) Place() string {
	place := "."
	if reported.File != nil {
		place = *reported.File
	}
	if reported.Line != nil {
		place = fmt.Sprintf("%s:%d", place, *reported.Line)
	}
	return place + " " + reported.Rule
}

// Places are each finding's Place, sorted.
func Places(findings []Reported) []string {
	places := make([]string, 0, len(findings))
	for _, finding := range findings {
		places = append(places, finding.Place())
	}
	slices.Sort(places)
	return places
}

// Ended is a StepEnded as its name, its outcome and, for a skip that gives one, its reason.
func (reported Reported) Ended() string {
	ended := reported.Name + " " + reported.Outcome
	if reported.Reason != nil {
		ended += " " + *reported.Reason
	}
	return ended
}
