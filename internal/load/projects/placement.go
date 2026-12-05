package main

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/platform"
)

// placement is where the include directories' sources check. node is the sources under Node's declarations, the files
// whose own first program Load gives them. refused is the sources Load's checker refuses alone, each with the codes it
// refuses it with, sorted and once each, and apple the sources whose programs reach Apple's bindings: the projects
// leave out both. unbuilt is each source Load refuses before it builds a program at all, for another reason than
// Apple's bindings, with that reason: it has no Node view to match, so it stays standalone. Each list is sorted, by
// path from the repository's root.
type placement struct {
	node    []string
	refused map[string][]string
	apple   []string
	unbuilt []string
}

// leftOut is every source the projects leave out, sorted.
func (placed placement) leftOut() []string {
	left := append(slices.Collect(maps.Keys(placed.refused)), placed.apple...)
	slices.Sort(left)
	return left
}

// place asks load.UsesNodeModules of load.Unchecked for each source alone, its imports and the prelude, as Load asks
// it of the program it builds first, and then load.Load for its checker's verdict.
func place(repository string) (placement, error) {
	all, sourcesError := sources(repository)
	if sourcesError != nil {
		return placement{}, sourcesError
	}
	absolute, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		return placement{}, absolutePathError
	}
	node := make([]bool, len(all))
	apple := make([]bool, len(all))
	codes := make([][]string, len(all))
	unbuilt := make([]error, len(all))
	failures := make([]error, len(all))
	next := make(chan int)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for index := range next {
				paths := []string{filepath.Join(absolute, filepath.FromSlash(all[index]))}
				program, uncheckedError := load.Unchecked(paths)
				// Load generates the Apple frameworks' bindings from the SDK only on a Mac (internal/load/apple.go) and
				// answers platform.Missing elsewhere; on a Mac the program holds the binding files themselves.
				var missing *platform.Missing
				switch {
				case errors.As(uncheckedError, &missing):
					apple[index] = true
				case uncheckedError != nil:
					unbuilt[index] = fmt.Errorf("%s: %w", all[index], uncheckedError)
				case slices.ContainsFunc(program.GetSourceFiles(), load.IsApple):
					apple[index] = true
				default:
					node[index] = load.UsesNodeModules(program)
					refusedCodes, loadError := checkerRefusal(paths)
					if loadError != nil {
						failures[index] = fmt.Errorf("%s: %w", all[index], loadError)
					}
					codes[index] = refusedCodes
				}
			}
		})
	}
	for index := range all {
		next <- index
	}
	close(next)
	workers.Wait()
	if failure := errors.Join(failures...); failure != nil {
		return placement{}, failure
	}
	placed := placement{node: []string{}, refused: map[string][]string{}, apple: []string{}, unbuilt: []string{}}
	for index, path := range all {
		switch {
		case apple[index]:
			placed.apple = append(placed.apple, path)
		case unbuilt[index] != nil:
			placed.unbuilt = append(placed.unbuilt, unbuilt[index].Error())
		case len(codes[index]) > 0:
			placed.refused[path] = codes[index]
		case node[index]:
			placed.node = append(placed.node, path)
		}
	}
	return placed, nil
}

// diagnosticCode is a diagnostic's code, on the first line of how Load writes it: file:line:column: error TS2345: ...
var diagnosticCode = regexp.MustCompile(`error (TS[0-9]+): `)

// checkerRefusal is the codes Load's checker refuses paths with, sorted and once each, and none when it accepts them.
// Any other error from Load is an error here: Load built the program's first view, so a failure past it is no verdict.
func checkerRefusal(paths []string) ([]string, error) {
	_, loadError := load.Load(paths)
	var checkError *load.CheckError
	if !errors.As(loadError, &checkError) {
		return nil, loadError
	}
	codes := []string{}
	for _, diagnostic := range checkError.Diagnostics {
		firstLine, _, _ := strings.Cut(diagnostic, "\n")
		match := diagnosticCode.FindStringSubmatch(firstLine)
		if match == nil {
			return nil, fmt.Errorf("a diagnostic with no code: %s", firstLine)
		}
		codes = append(codes, match[1])
	}
	slices.Sort(codes)
	return slices.Compact(codes), nil
}
