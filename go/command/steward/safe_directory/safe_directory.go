// Package safe_directory is what a git run steward makes passes to read a repository another account owns: Loom's
// runner lays an integrate job's history root's, its directories 0755 and its files 0644, and the job runs as an
// account of its own, so git refuses the history as of dubious ownership unless safe.directory names it. Git reads
// safe.directory only from protected configuration, the system's, the global one and the command line's, and steward's
// git runs with the first two out of reach (toolchain.GitEnvironment), so the command line is where it is named, on
// each run, as cohere's integrate job names its history (J-ws9hb0q: `git diff` fell back to `--no-index`, exit 129).
package safe_directory

import "path/filepath"

// Arguments are git's options that name directory a safe repository, `-c safe.directory=<directory>`, the directory
// whole and its links resolved, since git compares safe.directory with the repository's path as it resolves it; as
// given where it can't be resolved, which names it as nearly as it can. A repository the run's own account owns is
// safe without it, so passing it for one changes nothing.
func Arguments(directory string) []string {
	named := directory
	if absolute, absoluteError := filepath.Abs(directory); absoluteError == nil {
		named = absolute
	}
	if resolved, resolveError := filepath.EvalSymlinks(named); resolveError == nil {
		named = resolved
	}
	return []string{"-c", "safe.directory=" + named}
}
