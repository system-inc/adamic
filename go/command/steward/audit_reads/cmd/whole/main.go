// Command whole holds every trace of a whole traced run to the keys of the checkout at root: `whole <root> <out>
// <workers> <traces>`. Every unit is keyed first, once, in unit_keys' order, and the workers share what was keyed. Each
// trace is read from zstd and answered with a line of JSON. With no trace it keys the units in order and in reverse,
// from a tree opened for each, and says which hold something else. Never landed.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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

	machine []audit_reads.MachineRead
}

// orderedKeys are a tree's keys with every unit keyed already, so no trace decides which unit is keyed before another.
// They are only read once made, by every worker.
type orderedKeys struct {
	audit_reads.Keys
	held    map[string]audit_reads.Held
	refused map[string]error
}

// Held is what the unit's key was found to hold when the tree was keyed.
func (ordered orderedKeys) Held(importPath string) (audit_reads.Held, error) {
	if refusal, isRefused := ordered.refused[importPath]; isRefused {
		return audit_reads.Held{}, refusal
	}
	held, isKeyed := ordered.held[importPath]
	if !isKeyed {
		return audit_reads.Held{}, fmt.Errorf("%s wasn't keyed before the traces were read", importPath)
	}
	return held, nil
}

// keyedInOrder opens the checkout at root and keys each of its units, by import path as unit_keys does, or in reverse.
func keyedInOrder(root string, reverse bool) orderedKeys {
	began := time.Now()
	keys, keysError := audit_reads.OpenKeys(root, "")
	if keysError != nil {
		panic(keysError)
	}
	ordered := orderedKeys{Keys: keys, held: map[string]audit_reads.Held{}, refused: map[string]error{}}
	units := []string{}
	for _, importPath := range keys.Units() {
		units = append(units, importPath)
	}
	slices.Sort(units)
	if reverse {
		slices.Reverse(units)
	}
	for _, importPath := range units {
		held, heldError := keys.Held(importPath)
		if heldError != nil {
			ordered.refused[importPath] = heldError
			fmt.Println("REFUSED", importPath, heldError)
			continue
		}
		ordered.held[importPath] = held
	}
	fmt.Printf("keyed %d units, reverse %v, %d refused, in %.1f s\n", len(units), reverse, len(ordered.refused),
		time.Since(began).Seconds())
	return ordered
}

// keysApart keys root's units in order and in reverse and names each unit whose key holds something else.
func keysApart(root string) int {
	first, second := keyedInOrder(root, false), keyedInOrder(root, true)
	apart := len(first.refused) + len(second.refused)
	for importPath, held := range first.held {
		if !reflect.DeepEqual(held, second.held[importPath]) {
			apart++
			fmt.Println("APART", importPath)
		}
	}
	fmt.Println("apart or refused:", apart)
	return apart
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
	said.machine = report.Machine
	return said
}

func main() {
	root, out := os.Args[1], os.Args[2]
	workers, workersError := strconv.Atoi(os.Args[3])
	if workersError != nil {
		panic(workersError)
	}
	files := slices.Clone(os.Args[4:])
	if len(files) == 0 {
		if keysApart(root) != 0 {
			os.Exit(1)
		}
		return
	}
	keys := keyedInOrder(root, false)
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
	paths := machinePaths{}
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			for file := range queue {
				said := audited(file, keys)
				mutex.Lock()
				done++
				if encodeError := encoder.Encode(said); encodeError != nil {
					panic(encodeError)
				}
				for _, read := range said.machine {
					paths.add(read)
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
	if writeError := paths.write(out + ".paths"); writeError != nil {
		panic(writeError)
	}
	fmt.Println("audited", done, "of", len(files))
}
