package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// A machinePath is one path of the kernel's or the system's that the traced tests reached, folded: how many reads of it
// the audit counted, and each package that reached it with the ways it did. Whether a system file is the image's or the
// machine's isn't said, since a trace holds a path and never what laid the file there.
type machinePath struct {
	Place    audit_reads.Place   `json:"place"`
	Path     string              `json:"path"`
	Reads    int                 `json:"reads"`
	Packages map[string][]string `json:"packages"`
}

// machinePaths are the paths of a whole run, by place and path.
type machinePaths map[[2]string]*machinePath

// add counts read among the paths.
func (paths machinePaths) add(read audit_reads.MachineRead) {
	folded := audit_reads.FoldedPath(read.Path)
	key := [2]string{string(read.Place), folded}
	if paths[key] == nil {
		paths[key] = &machinePath{Place: read.Place, Path: folded, Packages: map[string][]string{}}
	}
	held := paths[key]
	held.Reads++
	ways := append(slices.Clone(held.Packages[read.Unit]), read.Ways...)
	slices.Sort(ways)
	held.Packages[read.Unit] = slices.Compact(ways)
}

// write writes a line of JSON a path to name, sorted, and says how many paths and reads each place has.
func (paths machinePaths) write(name string) error {
	written, createError := os.Create(name)
	if createError != nil {
		return createError
	}
	encoder := json.NewEncoder(written)
	counts, reads := map[audit_reads.Place]int{}, map[audit_reads.Place]int{}
	for _, key := range slices.SortedFunc(maps.Keys(paths), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		counts[paths[key].Place]++
		reads[paths[key].Place] += paths[key].Reads
		if encodeError := encoder.Encode(paths[key]); encodeError != nil {
			return encodeError
		}
	}
	for _, place := range slices.Sorted(maps.Keys(counts)) {
		fmt.Printf("machine paths: %s %d paths, %d reads\n", place, counts[place], reads[place])
	}
	return written.Close()
}
