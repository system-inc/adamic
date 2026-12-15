package build_floor

import "testing"

// A submodule that isn't checked out leaves its directory absent from the checkout, and a build of that directory is
// still the gitlink's own: its commit is in the key whole. Without the gitlink the same build is wide, saying the
// directory can't be listed.
func TestAnAbsentSubmodulesDirectoryIsCoveredByItsGitlink(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`build_cache.GoBuild(test, "out", "./vendor/sub", nil) // LAbsent`)
	floor := New(floorCheckout(test, floorFiles(source, nil)), floorBaseline(test, `{}`))

	held := floorUnit(nil)
	held.Gitlinks = []string{"vendor/sub"}
	assertFloorWide(test, floor.Judge(held), source)

	unheld := floor.Judge(floorUnit(nil))
	assertFloorWide(test, unheld, source, floorWideWant{
		marker:   "LAbsent",
		call:     "build_cache.GoBuild",
		whyParts: []string{"it builds vendor/sub, which can't be listed"},
	})
}
