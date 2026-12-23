package receipts

import (
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A lookAt is a path as a run looked at it: Itself is a look that stopped at a link there and didn't follow it.
type lookAt struct {
	Path   string
	Itself bool
}

// A sight is what a run was shown at one path before it made anything there itself: whether it read or measured it,
// listed it, or found nothing, and what the answers showed it to be. Failed is an error that says none of these, and By
// the first program that looked.
type sight struct {
	Content bool
	Listed  bool
	Exists  bool
	Missing bool
	Folder  bool
	// NotFolder is a path that was there and was no folder, or one below such a path.
	NotFolder bool
	Link      bool
	// Unsure is an open to read and write that would make the file where there was none, and doesn't say which it did.
	Unsure bool
	Failed string
	// Made is a path the run made something at, which shows that nothing was there and asks no more.
	Made bool
	By   string
}

// String is what the run was shown, in words.
func (seen *sight) String() string {
	said := []string{}
	for _, each := range []struct {
		is   bool
		name string
	}{
		{seen.Missing, "nothing"}, {seen.Folder, "a folder"}, {seen.Link, "a link"}, {seen.NotFolder, "no folder"},
		{seen.Exists && !seen.Folder && !seen.Link, "something"},
	} {
		if each.is {
			said = append(said, each.name)
		}
	}
	return strings.Join(said, " and ")
}

// fail notes what a failed call's error showed: nothing there, or what is there. Any other error says too little.
func (seen *sight) fail(call build_cache.TraceCall, failed string) {
	switch {
	case failed == "ENOENT":
		seen.Missing = true
	case failed == "ENOTDIR":
		seen.NotFolder = true
	case failed == "EEXIST":
		seen.Exists = true
	case failed == "EISDIR" || failed == "ENOTEMPTY":
		seen.Exists, seen.Folder = true, true
	case failed == "EINVAL" && strings.HasPrefix(call.Name, "readlink"):
		// It is there, and it's no link, which its content or its kind says too.
		seen.Exists, seen.Content = true, true
	case failed == "ELOOP" && strings.Contains(call.Arguments, "O_NOFOLLOW"):
		seen.Exists, seen.Link, seen.Content = true, true, true
	case failed == "EINTR":
		// The call was cut off and says nothing. What the program asked, it asked again.
	default:
		if seen.Failed == "" {
			seen.Failed = failed + " from " + call.Name
		}
	}
}
