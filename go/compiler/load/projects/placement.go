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

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/platform"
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

// verdict is where one source checks: under Node's declarations, reaching Apple's bindings, refused by Load's checker
// with codes, sorted and once each, or unbuilt, with the reason Load builds it no program.
type verdict struct {
	node    bool
	apple   bool
	codes   []string
	unbuilt error
}

// place is where each of all, sources by path from the repository's root, checks alone, with its imports and the
// prelude, as placeSource answers it. The generator places every source at once and each test a shard of them.
func place(repository string, all []string) (placement, error) {
	absolute, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		return placement{}, absolutePathError
	}
	verdicts := make([]verdict, len(all))
	failures := make([]error, len(all))
	next := make(chan int)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for index := range next {
				placed, placeError := placeSource(filepath.Join(absolute, filepath.FromSlash(all[index])))
				if placeError != nil {
					failures[index] = fmt.Errorf("%s: %w", all[index], placeError)
				}
				verdicts[index] = placed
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
		case verdicts[index].apple:
			placed.apple = append(placed.apple, path)
		case verdicts[index].unbuilt != nil:
			placed.unbuilt = append(placed.unbuilt, fmt.Sprintf("%s: %v", path, verdicts[index].unbuilt))
		case len(verdicts[index].codes) > 0:
			placed.refused[path] = verdicts[index].codes
		case verdicts[index].node:
			placed.node = append(placed.node, path)
		}
	}
	return placed, nil
}

// placeSource is where one source, by its absolute path, checks: load.UsesNodeModules of the program Load builds
// first, load.Unchecked's, whether that program reaches Apple's bindings, and load.Load's verdict. It asks load.Load
// first. A checked program that isn't Node's is the very program Load builds first (go/compiler/load/load.go's load
// keeps built.program unless UsesNodeModules answers yes of it), so both answers read off it; one UsesNodeModules
// answers yes of is Node's, since it holds the first program's files. Only a Node program, a refusal or another error
// asks load.Unchecked for the first program as well, so most sources cost one program, never two.
func placeSource(path string) (verdict, error) {
	checked, loadError := load.Load([]string{path})
	// Load generates the Apple frameworks' bindings from the SDK only on a Mac (go/compiler/load/apple.go) and answers
	// platform.Missing elsewhere, from the first program, before it checks; on a Mac the program holds the binding
	// files themselves.
	var missing *platform.Missing
	switch {
	case errors.As(loadError, &missing):
		return verdict{apple: true}, nil
	case loadError == nil && !load.UsesNodeModules(checked.CompilerProgram()):
		return verdict{apple: slices.ContainsFunc(checked.CompilerProgram().GetSourceFiles(), load.IsApple)}, nil
	}
	program, uncheckedError := load.Unchecked([]string{path})
	var checkError *load.CheckError
	switch {
	case errors.As(uncheckedError, &missing):
		return verdict{apple: true}, nil
	case uncheckedError != nil:
		return verdict{unbuilt: uncheckedError}, nil
	case slices.ContainsFunc(program.GetSourceFiles(), load.IsApple):
		return verdict{apple: true}, nil
	case loadError == nil:
		return verdict{node: load.UsesNodeModules(program)}, nil
	case errors.As(loadError, &checkError):
		codes, codesError := refusedCodes(checkError)
		return verdict{codes: codes}, codesError
	default:
		// Load built the program's first view, so a failure past it is no verdict.
		return verdict{}, loadError
	}
}

// diagnosticCode is a diagnostic's code, on the first line of how Load writes it: file:line:column: error TS2345: ...
var diagnosticCode = regexp.MustCompile(`error (TS[0-9]+): `)

// refusedCodes is the codes Load's checker refused a program with, sorted and once each.
func refusedCodes(checkError *load.CheckError) ([]string, error) {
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
