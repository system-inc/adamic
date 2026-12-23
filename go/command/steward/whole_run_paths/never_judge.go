package whole_run_paths

import (
	"path"
	"slices"
	"strings"
)

// NeverJudge names the files under a listed folder that judge nothing, in three kinds: Files by their whole paths from
// the root, Endings by how a file's own name ends, and Folders by the name of any folder a file lies in, as one whole
// part of its path.
type NeverJudge struct {
	Files   []string
	Endings []string
	Folders []string
}

// Names says place, a file's path from the root, is one of never's.
func (never NeverJudge) Names(place string) bool {
	folder, name := path.Split(place)
	return slices.Contains(never.Files, place) ||
		slices.ContainsFunc(never.Endings, func(ending string) bool { return strings.HasSuffix(name, ending) }) ||
		slices.ContainsFunc(strings.Split(folder, "/"), func(part string) bool {
			return part != "" && slices.Contains(never.Folders, part)
		})
}
