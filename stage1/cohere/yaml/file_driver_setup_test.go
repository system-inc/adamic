package yaml

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"testing"
	"time"
)

// The gate selects each leaf in a fresh process. Run the setup test before m.Run
// so neither a shard's test clock nor its child deadline includes shared builds.
// The setup child also supports uncached proof runs: its products remain valid
// until the parent has finished every selected leaf.
func TestMain(suite *testing.M) {
	flag.Parse()
	if os.Getenv("ADAMIC_FILE_DRIVER_SETUP_CHILD") == "1" {
		os.Exit(suite.Run())
	}
	pattern, compileError := regexp.Compile(flag.Lookup("test.run").Value.String())
	if compileError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, compileError)
		os.Exit(1)
	}
	selected := pattern.MatchString("TestFileDriver_Setup") || pattern.MatchString("TestFileDriverUnion")
	for shard := 0; shard < testFileDriverShards; shard++ {
		selected = selected || pattern.MatchString(fmt.Sprintf("TestFileDriver_%03d", shard))
	}
	// Listing discovers leaves without preparing their products.
	if !selected || flag.Lookup("test.list").Value.String() != "" {
		os.Exit(suite.Run())
	}
	directory, temporaryDirectoryError := os.MkdirTemp("", "yaml-file-driver-state-")
	if temporaryDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, temporaryDirectoryError)
		os.Exit(1)
	}
	manifest := filepath.Join(directory, "state.json")
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	command := exec.CommandContext(
		timeoutContext,
		os.Args[0],
		"-test.run=^TestFileDriver_Setup$",
		"-test.timeout=90s",
		"-test.v",
	)
	command.Env = append(os.Environ(), "ADAMIC_FILE_DRIVER_SETUP_CHILD=1", "ADAMIC_FILE_DRIVER_STATE="+manifest)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	// WaitDelay: the child writes straight to this process's own stdout and stderr files, so exec copies nothing and
	// no read can be cut short; the delay only bounds the wait after the deadline kills the group.
	command.WaitDelay = time.Second
	setupError := command.Run()
	cancel()
	if setupError == nil {
		setupError = fileDriverReadState(manifest)
	}
	if setupError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "file-driver setup:", setupError)
		removeFileDriverState(directory)
		os.Exit(1)
	}
	status := suite.Run()
	if !removeFileDriverState(directory) && status == 0 {
		status = 1
	}
	os.Exit(status)
}

// removeFileDriverState removes the setup child's state directory and says whether it went. One left behind holds the
// setup's products' state in the system's temporary directory, which nothing else clears, so the run fails.
func removeFileDriverState(directory string) bool {
	removeError := os.RemoveAll(directory)
	if removeError == nil {
		return true
	}
	// Ignored: the run exits nonzero when this returns false, and stderr is the only place left to say why.
	fmt.Fprintln(os.Stderr, "removing the file-driver state:", removeError)
	return false
}

type fileDriverManifest struct {
	Inputs                         []string
	Expected                       [][]byte
	Binary, Emitted, Runner, Entry string
}

func fileDriverPublish(test *testing.T, state *fileDriverState) {
	test.Helper()
	path := os.Getenv("ADAMIC_FILE_DRIVER_STATE")
	if path == "" {
		test.Fatal("setup must run through the TestMain preflight")
	}
	data, encodeError := json.Marshal(
		fileDriverManifest{state.inputs, state.expected, state.binary, state.emitted, state.runner, state.entry},
	)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(path, data, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
}

func fileDriverReadState(path string) error {
	data, readError := os.ReadFile(path)
	if readError != nil {
		return readError
	}
	var manifest fileDriverManifest
	if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
		return decodeError
	}
	fileDriverShared = &fileDriverState{
		manifest.Inputs,
		manifest.Expected,
		manifest.Binary,
		manifest.Emitted,
		manifest.Runner,
		manifest.Entry,
	}
	return nil
}
