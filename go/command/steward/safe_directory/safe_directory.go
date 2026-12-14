// Package safe_directory is what a git run steward makes passes to read a repository another account owns: Loom's
// runner lays an integrate job's history root's, its directories 0755 and its files 0644, and the job runs as an
// account of its own, so git refuses the history as of dubious ownership unless safe.directory names it. Git reads
// safe.directory only from protected configuration, the system's, the global one and the command line's, and steward's
// git runs with the first two out of reach (toolchain.GitEnvironment), so the command line is where it is named, on
// each run, as cohere's integrate job names its history (J-ws9hb0q: `git diff` fell back to `--no-index`, exit 129).
package safe_directory

import "path/filepath"

// Arguments are git's options that name directory a safe repository, `-c safe.directory=<directory>`, directory named
// as resolved says. A repository the run's own account owns is safe without it, so passing it for one changes nothing.
func Arguments(directory string) []string {
	return []string{"-c", "safe.directory=" + resolved(directory)}
}

// Variables are the environment that names directory a safe repository to every git a child process runs, for a tool
// steward runs that runs git itself, such as go/tests/admission/manifest.py, where no option of steward's reaches:
// GIT_CONFIG_COUNT=1, GIT_CONFIG_KEY_0=safe.directory and GIT_CONFIG_VALUE_0=<directory>, directory named as resolved
// says. Git reads the GIT_CONFIG_COUNT pairs as the command scope, as it reads `-c`, which is protected configuration,
// so safe.directory named there is honored. They replace any GIT_CONFIG_COUNT pairs of the run's own environment, so
// a tool handed them reads this one setting from the environment and no other.
func Variables(directory string) map[string]string {
	return map[string]string{
		"GIT_CONFIG_COUNT":   "1",
		"GIT_CONFIG_KEY_0":   "safe.directory",
		"GIT_CONFIG_VALUE_0": resolved(directory),
	}
}

// resolved is directory as git names a repository it compares with safe.directory: whole and with its links
// resolved, since git compares safe.directory with the repository's path as it resolves it; as given where it can't
// be resolved, which names it as nearly as it can.
func resolved(directory string) string {
	named := directory
	if absolute, absoluteError := filepath.Abs(directory); absoluteError == nil {
		named = absolute
	}
	if resolvedPath, resolveError := filepath.EvalSymlinks(named); resolveError == nil {
		named = resolvedPath
	}
	return named
}
