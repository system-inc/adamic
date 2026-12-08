package darwin

import "encoding/json"

// legVerdict is what the records say of a candidate at its darwinPaths (readVerdict): the green record it passes on,
// or, without one, whose a miss is.
type legVerdict struct {
	// digest is the candidate's darwinPaths, which every record read was matched by.
	digest string
	// green is the file name of the first green record at digest, "" when none is, and record is what it holds.
	green  string
	record map[string]json.RawMessage
	// failed is why the first record at digest that says its tests failed on the pool Mac isn't green, "" when none
	// does: the change's red.
	failed string
	// toolsDiffer is why the first record at digest run with other tools than the base declares isn't green, "" when
	// none was.
	toolsDiffer string
	// why is the first reason a record at digest isn't green, "" when no record is at digest.
	why string
}
