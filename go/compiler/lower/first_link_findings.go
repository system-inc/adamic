package lower

import "errors"

// firstLinkFindings is every stop one run of a judging pass met, in the order it met them, which the pass
// returns in a first-link lowering in place of its first, so firstLinkPass traps them together and runs it
// once, not once for each (#vkfjcc1). Any other lowering returns the first alone, as it always has.
type firstLinkFindings struct {
	stops []error
	// rerun is whether a judgment in the run stopped at its own first stop, so what it would have met past
	// that is unjudged, and the pass runs again once these are trapped.
	rerun bool
	// found is each stop's text, so a stop a later round of the same run meets again is taken once.
	found map[string]bool
}

// add takes stop, unless the run met it already.
func (findings *firstLinkFindings) add(stop error) {
	text := stop.Error()
	if findings.found[text] {
		return
	}
	if findings.found == nil {
		findings.found = map[string]bool{}
	}
	findings.found[text] = true
	findings.stops = append(findings.stops, stop)
}

// stopError is the findings as the pass's stop, or nil when the run met none.
func (findings *firstLinkFindings) stopError() error {
	if len(findings.stops) == 0 {
		return nil
	}
	return findings
}

func (findings *firstLinkFindings) Error() string {
	return errors.Join(findings.stops...).Error()
}

// Unwrap is the stops, so errors.As finds the first NotYet or Refused among them.
func (findings *firstLinkFindings) Unwrap() []error {
	return findings.stops
}
