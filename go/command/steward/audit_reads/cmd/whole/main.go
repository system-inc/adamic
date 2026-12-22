// Command whole holds every trace of a whole traced run to the keys of the checkout at root: one keyed tree a worker,
// each trace read from zstd, a line of JSON a trace and a summary a unit. Never landed.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

type answer struct {
	Trace    string         `json:"trace"`
	Seconds  float64        `json:"seconds"`
	Error    string         `json:"error,omitempty"`
	Runs     int            `json:"runs"`
	Held     int            `json:"held"`
	Units    []string       `json:"units"`
	Findings [][5]string    `json:"findings"`
	Doubts   []string       `json:"doubts"`
	Apart    map[string]int `json:"apart"`
}

func audited(file string, keys audit_reads.Keys) (said answer) {
	began := time.Now()
	said = answer{Trace: filepath.Base(file), Apart: map[string]int{}}
	defer func() { said.Seconds = time.Since(began).Seconds() }()
	command := exec.Command("zstd", "-dc", file)
	command.Stderr = os.Stderr
	text, pipeError := command.StdoutPipe()
	if pipeError != nil {
		said.Error = pipeError.Error()
		return said
	}
	if startError := command.Start(); startError != nil {
		said.Error = startError.Error()
		return said
	}
	trace, traceError := audit_reads.ReadTrace(text)
	if waitError := command.Wait(); waitError != nil {
		said.Error = "zstd: " + waitError.Error()
		return said
	}
	if traceError != nil {
		said.Error = traceError.Error()
		return said
	}
	if lost, openError := os.Open(strings.TrimSuffix(file, ".trace.zst") + ".lost"); openError == nil {
		losses, lostError := audit_reads.ReadLost(lost)
		lost.Close()
		if lostError != nil {
			said.Error = lostError.Error()
			return said
		}
		trace.Losses = append(trace.Losses, losses...)
	} else if !os.IsNotExist(openError) {
		said.Error = openError.Error()
		return said
	}
	report, auditError := audit_reads.Audit(trace, keys)
	if auditError != nil {
		said.Error = auditError.Error()
		return said
	}
	said.Runs, said.Held, said.Units, said.Doubts = report.Runs, report.Held, report.Units, report.Doubts
	for _, finding := range report.Findings {
		said.Findings = append(said.Findings, [5]string{
			finding.Unit, finding.File, string(finding.Kind), fmt.Sprint(finding.Process), finding.Why,
		})
	}
	for place, count := range report.Apart {
		said.Apart[fmt.Sprint(place)] = count
	}
	return said
}

func main() {
	root, out := os.Args[1], os.Args[2]
	workers, workersError := strconv.Atoi(os.Args[3])
	if workersError != nil {
		panic(workersError)
	}
	files := slices.Clone(os.Args[4:])
	size := func(file string) int64 {
		held, statError := os.Stat(file)
		if statError != nil {
			panic(statError)
		}
		return held.Size()
	}
	slices.SortFunc(files, func(a, b string) int { return int(size(b) - size(a)) })
	written, createError := os.Create(out)
	if createError != nil {
		panic(createError)
	}
	encoder := json.NewEncoder(written)
	queue := make(chan string)
	var mutex sync.Mutex
	var group sync.WaitGroup
	done := 0
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			keys, keysError := audit_reads.OpenKeys(root, "")
			if keysError != nil {
				panic(keysError)
			}
			for file := range queue {
				said := audited(file, keys)
				mutex.Lock()
				done++
				if encodeError := encoder.Encode(said); encodeError != nil {
					panic(encodeError)
				}
				if done%50 == 0 {
					fmt.Println("audited", done, "of", len(files))
				}
				mutex.Unlock()
			}
		}()
	}
	for _, file := range files {
		queue <- file
	}
	close(queue)
	group.Wait()
	if closeError := written.Close(); closeError != nil {
		panic(closeError)
	}
	fmt.Println("audited", done, "of", len(files))
}
