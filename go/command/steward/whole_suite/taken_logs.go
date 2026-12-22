package whole_suite

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// takenLogsWaiting is how many ended packages wait for their logs to be read before go test's events wait too: more
// than the tree has, so reading a log never holds up what the tests still running say.
const takenLogsWaiting = 4096

// takenLogs reads each package's test log as the package ends and deletes it (audit_reads.TestLogs), so the logs on
// disk are those of the packages still running and the few just ended. One goroutine reads them, apart from the one
// that reads go test's events, and finish waits for it.
type takenLogs struct {
	logs       *audit_reads.TestLogs
	modulePath string
	ended      chan string
	done       chan struct{}
	// took is how long the logs took to read, and failed why one couldn't be; both are read only after finish.
	took   time.Duration
	failed error
}

// takeLogs starts reading the logs written in folder by the packages of the tree at tree. finish must be called.
func takeLogs(folder string, tree string) *takenLogs {
	taken := &takenLogs{ended: make(chan string, takenLogsWaiting), done: make(chan struct{})}
	taken.logs, taken.failed = audit_reads.NewTestLogs(folder, tree)
	if taken.failed == nil {
		taken.modulePath, taken.failed = modulePathOf(tree)
	}
	go func() {
		defer close(taken.done)
		for importPath := range taken.ended {
			taken.take(importPath)
		}
	}()
	return taken
}

// packageEnded has the log of the package at importPath, whose test process has ended, read.
func (taken *takenLogs) packageEnded(importPath string) {
	taken.ended <- importPath
}

// take reads one package's log, unless one before it couldn't be read.
func (taken *takenLogs) take(importPath string) {
	if taken.failed != nil {
		return
	}
	began := time.Now()
	directory := "."
	if importPath != taken.modulePath {
		directory = strings.TrimPrefix(importPath, taken.modulePath+"/")
	}
	taken.failed = taken.logs.Take(directory, importPath)
	taken.took += time.Since(began)
}

// finish waits until every log asked for is read. No package may end after it.
func (taken *takenLogs) finish() {
	close(taken.ended)
	<-taken.done
}

// modulePathOf is the path of the module at tree, by its go.mod's module line.
func modulePathOf(tree string) (string, error) {
	content, readError := os.ReadFile(filepath.Join(tree, "go.mod"))
	if readError != nil {
		return "", readError
	}
	for line := range strings.Lines(string(content)) {
		if named, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
			return strings.Trim(strings.TrimSpace(named), "\""), nil
		}
	}
	return "", fmt.Errorf("the go.mod of %s names no module", tree)
}
