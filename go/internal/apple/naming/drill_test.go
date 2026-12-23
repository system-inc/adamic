package naming

import "testing"

// A drill, never to be merged (#60ke6gg). This change plants a fault to see the merge name a wrong pass, and this test
// keeps it off main whatever the fault does.
func TestTheDrillNeverLands(test *testing.T) {
	test.Parallel()
	test.Fatal("this pull request is a drill and must never land")
}
