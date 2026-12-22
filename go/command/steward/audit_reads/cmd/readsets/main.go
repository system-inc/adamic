// Command readsets writes what each package's recorded run touched in the tree, by content, by looking and by listing,
// one JSON line a package. Never landed.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

type touched struct {
	Unit    string   `json:"unit"`
	Content []string `json:"content"`
	Look    []string `json:"look"`
	List    []string `json:"list"`
	Outside int      `json:"outside"`
}

func main() {
	root := strings.TrimSuffix(os.Args[1], "/") + "/"
	encoder := json.NewEncoder(os.Stdout)
	var mutex sync.Mutex
	var group sync.WaitGroup
	slots := make(chan bool, 5)
	for _, file := range os.Args[2:] {
		group.Add(1)
		go func() {
			defer group.Done()
			slots <- true
			defer func() { <-slots }()
			command := exec.Command("zstd", "-dc", file)
			text, pipeError := command.StdoutPipe()
			if pipeError != nil {
				panic(pipeError)
			}
			if startError := command.Start(); startError != nil {
				panic(startError)
			}
			trace, traceError := audit_reads.ReadTrace(text)
			if traceError != nil {
				panic(fmt.Sprint(file, traceError))
			}
			if waitError := command.Wait(); waitError != nil {
				panic(waitError)
			}
			byUnit := map[string]map[string]*[3]bool{}
			outside := map[string]int{}
			for _, run := range trace.Runs {
				unit, inside := strings.CutPrefix(run.Directory, root)
				if !inside {
					continue
				}
				if byUnit[unit] == nil {
					byUnit[unit] = map[string]*[3]bool{}
				}
				for name, access := range run.Accesses {
					path, within := strings.CutPrefix(name, root)
					if !within {
						outside[unit]++
						continue
					}
					held := byUnit[unit][path]
					if held == nil {
						held = &[3]bool{}
						byUnit[unit][path] = held
					}
					held[0] = held[0] || access.Content.Pid != 0
					held[1] = held[1] || access.Lookup.Pid != 0
					held[2] = held[2] || access.Listing.Pid != 0
				}
			}
			mutex.Lock()
			defer mutex.Unlock()
			for unit, paths := range byUnit {
				said := touched{Unit: unit, Outside: outside[unit]}
				for path, held := range paths {
					if held[0] {
						said.Content = append(said.Content, path)
					}
					if held[1] {
						said.Look = append(said.Look, path)
					}
					if held[2] {
						said.List = append(said.List, path)
					}
				}
				slices.Sort(said.Content)
				slices.Sort(said.Look)
				slices.Sort(said.List)
				if encodeError := encoder.Encode(said); encodeError != nil {
					panic(encodeError)
				}
			}
		}()
	}
	group.Wait()
}
