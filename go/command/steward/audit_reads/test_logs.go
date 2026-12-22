package audit_reads

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/gotest"
)

// TestLogName is the file a package's test log is written to, in the directory of its own TestLogs takes it from.
const TestLogName = "testlog.txt"

// TestLogs are the test logs of a tree's packages, read one package at a time, as a Trace of the tree that Audit holds
// to its units' keys. A package's log is folder/<its directory from the tree's root>/testlog.txt, what go's testing
// writes under `-test.testlogfile`.
//
// A log holds what the test process itself asked of package os while its tests ran, and nothing else: no child
// process's reads, none made by a raw system call, and none made before the tests started, by a package's variables or
// by a TestMain. It says an open and never what the open was for, so a file opened to be written reads as read, and a
// directory opened reads as listed. Its Reader is the run's own number, since a log names no process.
type TestLogs struct {
	folder string
	root   string
	links  treeLinks
	runs   []TestRun
	cut    []string
	bytes  int64
}

// NewTestLogs are the test logs written in folder by the packages of the tree at root, none of them taken yet.
func NewTestLogs(folder string, root string) (*TestLogs, error) {
	resolvedRoot, resolveError := filepath.EvalSymlinks(root)
	if resolveError != nil {
		return nil, resolveError
	}
	return &TestLogs{
		folder: folder,
		root:   filepath.ToSlash(root),
		links:  treeLinks{root: filepath.ToSlash(resolvedRoot), targets: map[string]string{}},
	}, nil
}

// Take reads the test log of the package at directory from the tree's root ("." for the root's own), importPath its
// import path, and deletes it: a suite's logs come to gigabytes, most of them the same few paths again, and what is
// kept is each path once. It is asked once the package's test process has ended. A package with no log is no run of
// the trace, which Audit doubts.
func (logs *TestLogs) Take(directory string, importPath string) error {
	name := filepath.Join(logs.folder, filepath.FromSlash(directory), TestLogName)
	file, openError := os.Open(name)
	if errors.Is(openError, fs.ErrNotExist) {
		return nil
	}
	if openError != nil {
		return openError
	}
	information, statError := file.Stat()
	lines, whole, readError := testLogLines(file)
	// Ignored: the file was only read, and testLogLines already said whether it read it whole.
	file.Close()
	if anyError := errors.Join(statError, readError); anyError != nil {
		return fmt.Errorf("the test log of %s: %w", importPath, anyError)
	}
	logs.bytes += information.Size()
	if !whole {
		logs.cut = append(logs.cut, importPath)
	}
	reader := Reader{Pid: len(logs.runs) + 1, Program: binaryOf(importPath)}
	run := TestRun{
		Pid:       reader.Pid,
		Program:   reader.Program,
		Directory: path.Join(logs.root, directory),
		Accesses:  map[string]Access{},
	}
	for _, read := range gotest.TreeReads(lines, filepath.FromSlash(run.Directory), filepath.FromSlash(logs.root)) {
		for _, reached := range []string{read.Path, logs.links.target(read.Path)} {
			if reached == "" {
				continue
			}
			name := path.Join(logs.root, reached)
			access := run.Accesses[name]
			if read.Kind == "open" {
				access.Content = reader
			} else {
				access.Lookup = reader
			}
			run.Accesses[name] = access
		}
	}
	logs.runs = append(logs.runs, run)
	return os.Remove(name)
}

// Trace is the trace of the logs taken, its runs by directory.
func (logs *TestLogs) Trace() Trace {
	runs := slices.Clone(logs.runs)
	slices.SortFunc(runs, func(one TestRun, other TestRun) int {
		return strings.Compare(one.Directory, other.Directory)
	})
	return Trace{Runs: runs}
}

// Cut are the import paths, sorted, of the packages taken whose log ends before its test process did, so it may hold
// less than was read.
func (logs *TestLogs) Cut() []string {
	return slices.Sorted(slices.Values(logs.cut))
}

// Bytes is how much the logs taken held.
func (logs *TestLogs) Bytes() int64 {
	return logs.bytes
}
