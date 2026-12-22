package audit_reads

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/gotest"
)

// TestLogName is the file a package's test log is written to, in the folder of its own ReadTestLogs reads it from.
const TestLogName = "testlog.txt"

// changedDirectoryLines are the lines testing's Chdir leaves in a test log, in order, each a whole line or, for the
// chdir, how it opens: it opens the directory the test is in, to come back to, moves, which reads `PWD` and logs the
// directory it moved to, and then reads `PWD` again to set it.
var changedDirectoryLines = []string{"open .", "getenv PWD", "chdir ", "getenv PWD"}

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

// testLogLines are the lines of log that say where it read: its header, each chdir, and each open and stat once for
// the directory it was made in, since a test can read one path hundreds of thousands of times. The open of `.` that
// testing's Chdir makes is left out, only where the log shows that Chdir whole (changedDirectoryLines). whole is
// whether the log opens with its header and ends with its last line: go's testing writes it through a buffer, so a
// process that dies leaves one cut anywhere.
func testLogLines(log io.Reader) (lines []string, whole bool, _ error) {
	taken := takenLines{seen: map[string]bool{}}
	reader := bufio.NewReader(log)
	for first := true; ; first = false {
		line, readError := reader.ReadString('\n')
		if errors.Is(readError, io.EOF) {
			taken.flush()
			return taken.lines, whole && line == "", nil
		}
		if readError != nil {
			return nil, false, readError
		}
		line = strings.TrimSuffix(line, "\n")
		if first {
			whole = line == gotest.LogHeaderLine
		}
		taken.take(line)
	}
}

// takenLines are the lines testLogLines keeps, seen the opens and stats kept since the last chdir, and held the lines
// that may be the start of testing's Chdir, kept back until the log says whether they are.
type takenLines struct {
	lines []string
	seen  map[string]bool
	held  []string
}

// take takes the log's next line.
func (taken *takenLines) take(line string) {
	next := changedDirectoryLines[len(taken.held)]
	if line != next && (next != "chdir " || !strings.HasPrefix(line, next)) {
		taken.flush()
		if line != changedDirectoryLines[0] {
			taken.keep(line)
			return
		}
	}
	taken.held = append(taken.held, line)
	if len(taken.held) == len(changedDirectoryLines) {
		taken.held = taken.held[1:]
		taken.flush()
	}
}

// flush keeps the lines held back, which are no Chdir's, or no more of one.
func (taken *takenLines) flush() {
	for _, line := range taken.held {
		taken.keep(line)
	}
	taken.held = nil
}

// keep keeps line when it says where the log read and hasn't been kept since the last chdir.
func (taken *takenLines) keep(line string) {
	switch {
	case line == gotest.LogHeaderLine || strings.HasPrefix(line, "chdir "):
		clear(taken.seen)
	case taken.seen[line] || !strings.HasPrefix(line, "open ") && !strings.HasPrefix(line, "stat "):
		return
	default:
		taken.seen[line] = true
	}
	taken.lines = append(taken.lines, line)
}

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
