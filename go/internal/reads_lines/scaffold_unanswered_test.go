package reads_lines

import "testing"

// TestScaffoldUnanswered always fails, in the third package of a run that runs two again.
func TestScaffoldUnanswered(test *testing.T) { test.Error("the planted failure past the cap") }
