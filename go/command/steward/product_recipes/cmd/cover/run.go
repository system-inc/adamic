package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/product_recipes/recipe_reads"
)

// A run is the kit's tests, built once with overlay, and where they keep what they make: a build cache of its own, so
// every product is built and none is found, whatever the machine holds.
type run struct {
	root     string
	overlay  string
	folder   string
	tracked  map[string]bool
	found    recipe_reads.Usage
	programs map[string]program
}

// shownOfFailure is how many of a failed test's last lines are said.
const shownOfFailure = 20

// A program is one package's test program and the product tests it holds, or why it didn't build.
type program struct {
	path   string
	tests  map[string]bool
	failed error
}

// tests runs tests, and each test they wait on, every one in a process of its own, and answers what they came to. With
// a process a test, a file read once a process is charged to each test that reads it and not to the first alone. A test
// this machine leaves out isn't run. Every package is built before any test runs, and one that doesn't build fails its
// own tests alone, as a test that fails does. An error is an order that can't be followed.
func (runs *run) tests(tests []string, waits map[string][]string) (recipe_reads.Ran, error) {
	ran := recipe_reads.Ran{Failed: map[string]error{}, Skipped: map[string]string{}}
	waves, wavesError := recipe_reads.WavesOf(tests, waits)
	if wavesError != nil {
		return ran, wavesError
	}
	for index, each := range waves {
		waves[index] = slices.DeleteFunc(each, func(test string) bool { return runs.found.Elsewhere(test) != "" })
	}
	for _, test := range slices.Concat(waves...) {
		directory, name, _ := strings.Cut(test, " ")
		if compileError := runs.compile(directory); compileError != nil {
			ran.Failed[test] = compileError
		} else if !runs.programs[directory].tests[name] {
			ran.Failed[test] = fmt.Errorf("%s holds no test %s", directory, name)
		}
	}
	for _, each := range waves {
		held := slices.DeleteFunc(each, func(test string) bool { return ran.Failed[test] != nil })
		built := make([][]*recipe_reads.Build, len(held))
		skipped := make([]string, len(held))
		failed := make([]error, len(held))
		room := make(chan struct{}, max(1, runtime.NumCPU()/8))
		var group sync.WaitGroup
		for index, test := range held {
			group.Go(func() {
				room <- struct{}{}
				defer func() { <-room }()
				built[index], skipped[index], failed[index] = runs.test(test)
			})
		}
		group.Wait()
		for index, test := range held {
			if failed[index] != nil {
				ran.Failed[test] = failed[index]
			}
			if skipped[index] != "" {
				ran.Skipped[test] = skipped[index]
			}
		}
		ran.Builds = append(ran.Builds, slices.Concat(built...)...)
	}
	return ran, nil
}

// compile builds directory's test program with the overlay, once a run, and lists the product tests it holds.
func (runs *run) compile(directory string) error {
	made, isMade := runs.programs[directory]
	if !isMade {
		made = runs.compiled(directory)
		runs.programs[directory] = made
	}
	return made.failed
}

// compiled is directory's test program, or why it isn't one.
func (runs *run) compiled(directory string) program {
	path := filepath.Join(runs.folder, strings.ReplaceAll(directory, "/", "+")+".test")
	command := exec.Command("go", "test", "-c", "-overlay", runs.overlay, "-o", path, "./"+directory)
	command.Dir = runs.root
	if output, runError := command.CombinedOutput(); runError != nil {
		return program{failed: fmt.Errorf("%s doesn't build with the kit's overlay: %w\n%s", directory, runError,
			output)}
	}
	list := exec.Command(path, "-test.list=^TestProduct_")
	list.Dir = filepath.Join(runs.root, filepath.FromSlash(directory))
	list.Env = recipe_reads.BuildEnvironment(os.Environ(), filepath.Join(runs.folder, "products"))
	listed, listError := list.Output()
	if listError != nil {
		return program{failed: fmt.Errorf("%s doesn't list its tests: %w", directory, listError)}
	}
	made := program{path: path, tests: map[string]bool{}}
	for _, name := range strings.Fields(string(listed)) {
		made.tests[name] = true
	}
	return made
}

// test runs one product test alone and answers what it built, and what it said as it skipped, if it did.
func (runs *run) test(named string) ([]*recipe_reads.Build, string, error) {
	directory, name, _ := strings.Cut(named, " ")
	log := filepath.Join(runs.folder, strings.ReplaceAll(directory, "/", "+")+"+"+name+".log")
	command := exec.Command(
		runs.programs[directory].path,
		"-test.run=^"+name+"$",
		"-test.testlogfile="+log,
		"-test.timeout=0",
		"-test.v",
	)
	command.Dir = filepath.Join(runs.root, filepath.FromSlash(directory))
	command.Env = recipe_reads.BuildEnvironment(os.Environ(), filepath.Join(runs.folder, "products"))
	output, runError := command.CombinedOutput()
	if runError != nil {
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		return nil, "", fmt.Errorf("%s failed, so what it reads isn't known: %w\n%s", named, runError,
			strings.Join(lines[max(0, len(lines)-shownOfFailure):], "\n"))
	}
	if !strings.Contains(string(output), "=== RUN   "+name+"\n") {
		return nil, "", fmt.Errorf("%s holds no test %s", directory, name)
	}
	file, openError := os.Open(log)
	if openError != nil {
		return nil, "", openError
	}
	products := filepath.Join(runs.folder, "products")
	builds, readError := recipe_reads.BuildsOf(file, runs.root, directory, runs.tracked, products)
	return builds, recipe_reads.SkipSaid(string(output), name), errors.Join(readError, file.Close())
}

// plant writes the controls' program into the tree at root and answers what takes it away. It stays for every run, so
// flow's recipe, whose own programs are all in the corpus's list today, has one to build.
func plant(root string) (func() error, error) {
	planted := filepath.Join(root, filepath.FromSlash(recipe_reads.ControlProgram))
	// Made new, so a file of that name in the tree is never written over.
	file, createError := os.OpenFile(planted, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if createError != nil {
		return nil, createError
	}
	_, writeError := file.WriteString(recipe_reads.ControlSource)
	if joined := errors.Join(writeError, file.Close()); joined != nil {
		return nil, errors.Join(joined, os.Remove(planted))
	}
	return func() error { return os.Remove(planted) }, nil
}

// runControls runs the controls with overlay, which holds ControlPatches. An error is a control that came out any other
// way than undeclared, or a run that failed.
func runControls(runs *run, waits map[string][]string) error {
	var tests []string
	for _, each := range recipe_reads.Controls() {
		tests = append(tests, each.Tests...)
	}
	slices.Sort(tests)
	ran, ranError := runs.tests(slices.Compact(tests), waits)
	if ranError != nil {
		return ranError
	}
	var failed error
	for _, test := range slices.Sorted(maps.Keys(ran.Failed)) {
		failed = errors.Join(failed, ran.Failed[test])
	}
	for _, each := range recipe_reads.Controls() {
		if said := each.Outcome(ran.Builds); said != each.Want() {
			failed = errors.Join(failed, fmt.Errorf("this run can't be believed of any recipe: of %s and its read of "+
				"%s it says %s, where it should say %s", each.Product, each.File+each.Other, said, each.Want()))
		}
	}
	return failed
}
