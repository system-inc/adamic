// Replay builds the guarded measurement worker with the census overlay.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	started := time.Now()
	code := run()
	// Ignored: the timing line is a note beside the exit code, which carries the run's verdict either way.
	fmt.Fprintf(os.Stderr, "replay total (including overlay and Go build): %s\n", time.Since(started))
	os.Exit(code)
}

func run() int {
	repository, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, workingDirectoryError)
		return 1
	}
	scratch, temporaryDirectoryError := os.MkdirTemp("", "latent-replay-")
	if temporaryDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, temporaryDirectoryError)
		return 1
	}
	// Ignored: the scratch holds only this run's overlay, so one left behind under the temporary directory changes no
	// result.
	defer os.RemoveAll(scratch)
	// Reads: measure/typescript/census/latent/make_overlay.py
	prepare := exec.Command(
		"python3",
		filepath.Join(repository, "measure/typescript/census/latent/make_overlay.py"),
		repository,
		scratch,
	)
	prepare.Stderr = os.Stderr
	if runError := prepare.Run(); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, runError)
		return 1
	}
	arguments := []string{
		"run",
		"-buildvcs=false",
		"-overlay=" + filepath.Join(scratch, "overlay.json"),
		"./measure/typescript/census/latent/replay/worker",
	}
	worker := exec.Command("go", append(arguments, os.Args[1:]...)...)
	worker.Stdout, worker.Stderr = os.Stdout, os.Stderr
	if runError := worker.Run(); runError != nil {
		if failure, ok := runError.(*exec.ExitError); ok {
			return failure.ExitCode()
		}
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, runError)
		return 1
	}
	return 0
}
