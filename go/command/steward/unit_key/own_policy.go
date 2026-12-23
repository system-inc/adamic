package unit_key

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// OwnPolicy is the policy of the tree at root as its own base, for a reader that keys one tree and compares it with
// none. A file the tree doesn't hold declares nothing, as in any Policy.
func OwnPolicy(root string) (Policy, error) {
	policy := Policy{}
	for _, file := range []struct {
		path            string
		base, candidate *[]byte
	}{
		{reads_lines.ExecutorsPath, &policy.BaseExecutors, &policy.CandidateExecutors},
		{compiler_census.MapPath, &policy.BaseCompilerMap, &policy.CandidateCompilerMap},
		{ProductOrderPath, &policy.BaseProductOrder, &policy.CandidateProductOrder},
	} {
		contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.path)))
		if readError != nil && !errors.Is(readError, fs.ErrNotExist) {
			return Policy{}, readError
		}
		*file.base, *file.candidate = contents, contents
	}
	return policy, nil
}
