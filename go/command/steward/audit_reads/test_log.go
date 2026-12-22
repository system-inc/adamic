package audit_reads

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/system-inc/steward-go/source/gotest"
)

// TestLogName is the file a package's test log is written to, in the folder of its own ReadTestLogs reads it from.
const TestLogName = "testlog.txt"

// ReadTestLogs reads the test logs of the packages that ran, by each one's directory from the tree's root ("." for the
// root's own) to its import path, as a Trace of the tree at root that Audit holds to its units' keys. A package's log
// is folder/<directory>/testlog.txt, what go's testing writes under `-test.testlogfile`. One with no log there is no
// run of the trace, which Audit doubts; cut are the import paths of those whose log ends before its test process did,
// so it may hold less than was read, sorted by directory.
//
// A log holds what the test process itself asked of package os while its tests ran, and nothing else: no child
// process's reads, none made by a raw system call, and none made before the tests started, by a package's variables or
// by a TestMain. It says an open and never what the open was for, so a file opened to be written reads as read, and a
// directory opened reads as listed. Its Reader is the run's own number, since a log names no process.
func ReadTestLogs(folder string, root string, packages map[string]string) (trace Trace, cut []string, _ error) {
	resolvedRoot, resolveError := filepath.EvalSymlinks(root)
	if resolveError != nil {
		return Trace{}, nil, resolveError
	}
	links := treeLinks{root: filepath.ToSlash(resolvedRoot), targets: map[string]string{}}
	for index, directory := range slices.Sorted(maps.Keys(packages)) {
		file, openError := os.Open(filepath.Join(folder, filepath.FromSlash(directory), TestLogName))
		if errors.Is(openError, fs.ErrNotExist) {
			continue
		}
		if openError != nil {
			return Trace{}, nil, openError
		}
		lines, whole, readError := testLogLines(file)
		// Ignored: the file was only read, and testLogLines already said whether it read it whole.
		file.Close()
		if readError != nil {
			return Trace{}, nil, fmt.Errorf("the test log of %s: %w", packages[directory], readError)
		}
		if !whole {
			cut = append(cut, packages[directory])
		}
		reader := Reader{Pid: index + 1, Program: binaryOf(packages[directory])}
		run := TestRun{
			Pid:       reader.Pid,
			Program:   reader.Program,
			Directory: path.Join(filepath.ToSlash(root), directory),
			Accesses:  map[string]Access{},
		}
		for _, read := range gotest.TreeReads(lines, filepath.FromSlash(run.Directory), root) {
			for _, reached := range []string{read.Path, links.target(read.Path)} {
				if reached == "" {
					continue
				}
				name := path.Join(filepath.ToSlash(root), reached)
				access := run.Accesses[name]
				if read.Kind == "open" {
					access.Content = reader
				} else {
					access.Lookup = reader
				}
				run.Accesses[name] = access
			}
		}
		trace.Runs = append(trace.Runs, run)
	}
	return trace, cut, nil
}
