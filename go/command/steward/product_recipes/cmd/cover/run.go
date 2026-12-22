package main

import (
	"errors"
	"fmt"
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
	programs map[string]string
}

// builds runs tests, and each test they wait on, every one in a process of its own, and answers what each built. With a
// process a test, a file read once a process is charged to each test that reads it and not to the first alone.
func (runs *run) builds(tests []string, waits map[string][]string) ([]*recipe_reads.Build, error) {
	waves, wavesError := recipe_reads.WavesOf(tests, waits)
	if wavesError != nil {
		return nil, wavesError
	}
	var found []*recipe_reads.Build
	for _, each := range waves {
		for _, test := range each {
			directory, _, _ := strings.Cut(test, " ")
			if compileError := runs.compile(directory); compileError != nil {
				return nil, compileError
			}
		}
		built := make([][]*recipe_reads.Build, len(each))
		failed := make([]error, len(each))
		room := make(chan struct{}, max(1, runtime.NumCPU()/8))
		var group sync.WaitGroup
		for index, test := range each {
			group.Go(func() {
				room <- struct{}{}
				defer func() { <-room }()
				built[index], failed[index] = runs.test(test)
			})
		}
		group.Wait()
		if joined := errors.Join(failed...); joined != nil {
			return nil, joined
		}
		found = append(found, slices.Concat(built...)...)
	}
	return found, nil
}

// compile builds directory's test program with the overlay, once a run.
func (runs *run) compile(directory string) error {
	if runs.programs[directory] != "" {
		return nil
	}
	program := filepath.Join(runs.folder, strings.ReplaceAll(directory, "/", "+")+".test")
	command := exec.Command("go", "test", "-c", "-overlay", runs.overlay, "-o", program, "./"+directory)
	command.Dir = runs.root
	if output, runError := command.CombinedOutput(); runError != nil {
		return fmt.Errorf("%s doesn't build with the kit's overlay: %w\n%s", directory, runError, output)
	}
	runs.programs[directory] = program
	return nil
}

// test runs one product test alone and answers what it built.
func (runs *run) test(named string) ([]*recipe_reads.Build, error) {
	directory, name, _ := strings.Cut(named, " ")
	log := filepath.Join(runs.folder, strings.ReplaceAll(directory, "/", "+")+"+"+name+".log")
	command := exec.Command(
		runs.programs[directory],
		"-test.run=^"+name+"$",
		"-test.testlogfile="+log,
		"-test.timeout=0",
		"-test.v",
	)
	command.Dir = filepath.Join(runs.root, filepath.FromSlash(directory))
	command.Env = recipe_reads.BuildEnvironment(os.Environ(), filepath.Join(runs.folder, "products"))
	output, runError := command.CombinedOutput()
	if runError != nil {
		return nil, fmt.Errorf("%s failed, so what it reads isn't known: %w\n%s", named, runError, output)
	}
	if !strings.Contains(string(output), "=== RUN   "+name+"\n") {
		return nil, fmt.Errorf("%s holds no test %s", directory, name)
	}
	file, openError := os.Open(log)
	if openError != nil {
		return nil, openError
	}
	builds, readError := recipe_reads.BuildsOf(file, runs.root, directory, runs.tracked)
	return builds, errors.Join(readError, file.Close())
}

// runControls runs the controls with overlay, which holds ControlPatches, and says each one's outcome. An error is a
// control that came out any other way than undeclared, or a run that failed.
func runControls(
	runs *run,
	waits map[string][]string,
	say func(line string),
) (failed error) {
	program := filepath.Join(runs.root, filepath.FromSlash(recipe_reads.ControlProgram))
	// Made new, so a file of that name in the tree is never written over.
	file, createError := os.OpenFile(program, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if createError != nil {
		return createError
	}
	defer func() { failed = errors.Join(failed, os.Remove(program)) }()
	_, writeError := file.WriteString(recipe_reads.ControlSource)
	if joined := errors.Join(writeError, file.Close()); joined != nil {
		return joined
	}
	runs.tracked[recipe_reads.ControlProgram] = true
	defer delete(runs.tracked, recipe_reads.ControlProgram)
	var tests []string
	for _, each := range recipe_reads.Controls() {
		tests = append(tests, each.Tests...)
	}
	slices.Sort(tests)
	builds, buildsError := runs.builds(slices.Compact(tests), waits)
	if buildsError != nil {
		return buildsError
	}
	for _, each := range recipe_reads.Controls() {
		said := each.Outcome(builds)
		say(fmt.Sprintf("control: %s without %s in its recipe: %s", each.Product, each.File, said))
		if said != "Undeclared" {
			failed = errors.Join(failed, fmt.Errorf("the control %s came out %s, want Undeclared, so this run can't "+
				"be believed of any recipe", each.Product, said))
		}
	}
	return failed
}
