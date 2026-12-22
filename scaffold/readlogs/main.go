// Command readlogs is a scaffold probe, never landed: it reads the logs under its first argument as runs of the tree at
// its second, through steward-go's TreeReads, and holds them to the tree's own keys by audit_reads.Audit.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/gotest"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

func main() {
	logs, root := os.Args[1], os.Args[2]
	trace := audit_reads.Trace{}
	walkError := filepath.WalkDir(logs, func(name string, entry fs.DirEntry, entryError error) error {
		if entryError != nil || entry.IsDir() {
			return entryError
		}
		content, readError := os.ReadFile(name)
		if readError != nil {
			return readError
		}
		relative, relativeError := filepath.Rel(logs, filepath.Dir(name))
		if relativeError != nil {
			return relativeError
		}
		directory := filepath.Join(root, relative)
		lines := strings.Split(string(content), "\n")
		reads := gotest.TreeReads(lines, directory, root)
		run := audit_reads.TestRun{Pid: len(trace.Runs) + 1, Program: path.Base(relative) + ".test",
			Directory: directory, Accesses: map[string]audit_reads.Access{}}
		reader := audit_reads.Reader{Pid: run.Pid, Program: run.Program}
		for _, read := range reads {
			at := path.Join(root, read.Path)
			access := run.Accesses[at]
			if read.Kind == "open" {
				access.Content = reader
			} else {
				access.Lookup = reader
			}
			run.Accesses[at] = access
		}
		trace.Runs = append(trace.Runs, run)
		fmt.Printf("LOG %s %d bytes, %d lines, %d in the tree, %d paths\n", relative, len(content), len(lines), len(reads),
			len(run.Accesses))
		return nil
	})
	if walkError != nil {
		fmt.Println("WALK", walkError)
		os.Exit(1)
	}
	began := time.Now()
	keys, keysError := audit_reads.OpenKeys(root, "")
	if keysError != nil {
		fmt.Println("KEYS", keysError)
		os.Exit(1)
	}
	fmt.Printf("OPENED keys in %s\n", time.Since(began).Round(time.Millisecond))
	began = time.Now()
	report, auditError := audit_reads.Audit(trace, keys)
	if auditError != nil {
		fmt.Println("AUDIT", auditError)
		os.Exit(1)
	}
	fmt.Printf("AUDITED in %s: %d runs, %d reads held, %d findings, apart %v\n", time.Since(began).Round(time.Millisecond),
		report.Runs, report.Held, len(report.Findings), report.Apart)
	for _, finding := range report.Findings {
		fmt.Printf("FINDING %s %s: %s\n", finding.Unit, finding.File, finding.Why)
	}
	for _, doubt := range report.Doubts {
		if !strings.Contains(doubt, "has no test binary's run") {
			fmt.Println("DOUBT", doubt)
		}
	}
}
