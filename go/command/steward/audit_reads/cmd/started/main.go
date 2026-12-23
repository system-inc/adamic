// Command started writes who started each program in a traced run's tests: `started <out> <workers> <traces>`, a line of
// JSON for each package, starting program, started program and way, with how often and how many paths it was once the
// numbers of a scratch path are folded. Only what ran under a test binary is said. A scaffold, never landed.
package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// numbers are what differs from one run to the next in a scratch path, and keyed a product's key.
var (
	numbers = regexp.MustCompile(`[0-9]{3,}`)
	keyed   = regexp.MustCompile(`[0-9a-f]{64}`)
)

type line struct {
	Unit    string `json:"unit"`
	By      string `json:"by"`
	Program string `json:"program"`
	InPlace bool   `json:"inPlace,omitempty"`
	Times   int    `json:"times"`
	Paths   int    `json:"paths"`
}

func must(failure error) {
	if failure != nil {
		panic(failure)
	}
}

func folded(program string) string {
	return numbers.ReplaceAllString(keyed.ReplaceAllString(program, "KEY"), "N")
}

func linesOf(file string) []line {
	command := exec.Command("zstd", "-dc", file)
	command.Stderr = os.Stderr
	text, pipeError := command.StdoutPipe()
	must(pipeError)
	must(command.Start())
	trace, traceError := audit_reads.ReadTrace(text)
	must(traceError)
	must(command.Wait())
	counted := map[line][2]int{}
	for _, run := range trace.Runs {
		for start, times := range run.Started {
			key := line{Unit: run.Directory, By: folded(start.By), Program: folded(start.Program), InPlace: start.InPlace}
			held := counted[key]
			counted[key] = [2]int{held[0] + times, held[1] + 1}
		}
	}
	lines := []line{}
	for key, held := range counted {
		key.Times, key.Paths = held[0], held[1]
		lines = append(lines, key)
	}
	slices.SortFunc(lines, func(a, b line) int {
		return cmp.Or(cmp.Compare(a.Unit, b.Unit), cmp.Compare(a.By, b.By), cmp.Compare(a.Program, b.Program))
	})
	fmt.Println("STARTS", filepath.Base(file), "runs", len(trace.Runs), "lines", len(lines), "losses", len(trace.Losses),
		"doubts", len(trace.Doubts)+len(trace.Unplaced)+len(trace.Unread))
	return lines
}

func main() {
	workers, workersError := strconv.Atoi(os.Args[2])
	must(workersError)
	out, createError := os.Create(os.Args[1])
	must(createError)
	encoder := json.NewEncoder(out)
	queue := make(chan string)
	var mutex sync.Mutex
	var group sync.WaitGroup
	written := 0
	for range workers {
		group.Go(func() {
			for file := range queue {
				lines := linesOf(file)
				mutex.Lock()
				for _, each := range lines {
					must(encoder.Encode(each))
				}
				written += len(lines)
				mutex.Unlock()
			}
		})
	}
	for _, file := range os.Args[3:] {
		if !strings.HasSuffix(file, ".trace.zst") {
			panic(file + " is no trace")
		}
		queue <- file
	}
	close(queue)
	group.Wait()
	must(out.Close())
	fmt.Println("started:", written, "lines of", len(os.Args)-3, "traces")
}
