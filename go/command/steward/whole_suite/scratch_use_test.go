package whole_suite

import "testing"

// A mountinfo field writes a space, a tab, a newline and a backslash as octal escapes, and a mount point is read with
// each one its byte again, while a backslash that opens no escape stays. Mutant: the field read as it is (the spaced
// mount point never matches a path under it).
func TestScratchUseReadsEachMountPointsEscapes(test *testing.T) {
	test.Parallel()
	for field, want := range map[string]string{
		`/run/loom-scratch`:         "/run/loom-scratch",
		`/mnt/two\040words`:         "/mnt/two words",
		`/mnt/a\011tab\134slash`:    "/mnt/a\ttab\\slash",
		`/mnt/no\escape\04`:         `/mnt/no\escape\04`,
		`/mnt/new\012line\040twice`: "/mnt/new\nline twice",
	} {
		if unescaped := unescapedMount(field); unescaped != want {
			test.Errorf("%q read as %q, want %q", field, unescaped, want)
		}
	}
}
