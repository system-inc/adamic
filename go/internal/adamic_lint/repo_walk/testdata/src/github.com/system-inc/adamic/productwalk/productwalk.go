// A product directory from go/compiler/build_cache is outside every package, but the rule can't trace it, so it is not
// flagged; this package sits under adamic's path because only adamic may import its internal packages.
package productwalk

import (
	"io/fs"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

func productDirectory() {
	_ = filepath.WalkDir(build_cache.Product("native-runtime"), func(path string, entry fs.DirEntry, err error) error {
		return err
	})
}
