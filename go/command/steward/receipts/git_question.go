package receipts

import (
	"path"
	"slices"
)

// GitQuestions are what a git command asks of the tree, for the few shapes the table answers itself (Keys' ruling on
// #mkjset0), and whether arguments are one of them. repository is where it ran from the tree's root, and saidNothing
// whether it printed nothing. A file answers with its mode and id, a folder with its tree's id and a submodule with its
// commit, so whatever would change what git prints changes an answer. The shapes are exact: another flag, another order
// or a word more is another question, which gets no receipt.
//
// diff-files compares working files, which no tree holds, so it counts only where it found none changed, and asks
// nothing then: what its paths hold is asked by the listing beside it.
func GitQuestions(arguments []string, repository string, saidNothing bool) (Questions, bool) {
	whole := Questions{{QuestionUnder, repository}: true}
	for _, shape := range [][]string{
		{"ls-files", "-s", "-v", "-z"},
		{"ls-files", "--stage", "-z"},
		{"ls-files", "--recurse-submodules", "-z"},
	} {
		if slices.Equal(arguments, shape) {
			return whole, true
		}
	}
	named := func(shape ...string) ([]string, bool) {
		if len(arguments) <= len(shape) || !slices.Equal(arguments[:len(shape)], shape) {
			return nil, false
		}
		return arguments[len(shape):], true
	}
	_, isCompared := named("--literal-pathspecs", "diff-files", "--ignore-submodules", "--name-only", "-z", "--")
	if isCompared {
		return Questions{}, saidNothing
	}
	paths, isShape := named("--literal-pathspecs", "ls-files", "-s", "-v", "-z", "--")
	if !isShape {
		return nil, false
	}
	asked := Questions{}
	for _, each := range paths {
		at := path.Join(repository, each)
		if path.IsAbs(each) || at != "." && (at == ".." || len(at) > 2 && at[:3] == "../") {
			return nil, false
		}
		asked[Question{QuestionUnder, at}] = true
	}
	return asked, true
}
