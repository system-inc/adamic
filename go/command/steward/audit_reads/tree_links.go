package audit_reads

import (
	"path/filepath"
)

// treeLinks are where paths of the tree at root, its links followed, land, each asked of the file system once.
type treeLinks struct {
	root    string
	targets map[string]string
}

// target is the path of the tree that relative lands on through a link, "" when it goes through none, lands outside
// the tree or isn't there. A read through a link reads its target, which the key must hold beside the link, as the
// BPF trace's audit holds it.
func (links treeLinks) target(relative string) string {
	target, asked := links.targets[relative]
	if asked {
		return target
	}
	resolved, resolveError := filepath.EvalSymlinks(filepath.Join(links.root, filepath.FromSlash(relative)))
	if resolveError == nil {
		if landed, inside := within(filepath.ToSlash(resolved), links.root); inside && landed != relative {
			target = landed
		}
	}
	links.targets[relative] = target
	return target
}
