package whole_suite

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/steward-go/source/steward"
)

// jobScratchVariable names the directory Loom's runner hands every job for its scratch: the job's own, on a disk with
// a project quota of its own that nothing else writes. A box's /tmp may be a tmpfs counted against the job's memory,
// as Cloud's is, where a whole suite's scratch takes the memory its tests run in.
const jobScratchVariable = "LOOM_JOB_SCRATCH"

// scratchRootOf is the directory a step makes its scratch in, with the variable read through lookup, as os.LookupEnv
// reads the process's: the job's scratch jobScratchVariable names, cleaned, when it is an absolute path to a
// directory, and the machine's temporary directory when it is unset or empty, as sandboxed-job.sh reads it. A
// variable set to anything else answers the temporary directory too, with why the variable wasn't taken, so the step
// says it: the scratch still has a place to go, and the suite may still fit there.
func scratchRootOf(lookup func(name string) (string, bool)) (string, error) {
	temporary := filepath.Clean(os.TempDir())
	named, set := lookup(jobScratchVariable)
	if !set || named == "" {
		return temporary, nil
	}
	if !filepath.IsAbs(named) {
		return temporary, fmt.Errorf("%s is %q, a relative path", jobScratchVariable, named)
	}
	root := filepath.Clean(named)
	information, statError := os.Stat(root)
	if statError != nil {
		// The stat's own error names the path, so the words before it don't.
		return temporary, fmt.Errorf("%s names a path that can't be read: %w", jobScratchVariable, statError)
	}
	if !information.IsDir() {
		return temporary, fmt.Errorf("%s is %s, which isn't a directory", jobScratchVariable, root)
	}
	return root, nil
}

// scratchRoot is scratchRootOf's directory, with a variable it didn't take said on stepName's output.
func scratchRoot(stepContext *steward.Context, stepName string, lookup func(name string) (string, bool)) string {
	root, notTaken := scratchRootOf(lookup)
	if notTaken != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch goes in %s, since %v\n", stepName, root, notTaken)
	}
	return root
}
