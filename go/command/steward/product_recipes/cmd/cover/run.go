package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// productOrderPath is the settle's order: which product tests each one waits on.
const productOrderPath = "go/command/steward/policy/product-order.json"

// A wave is the product tests that can run at once, each as `<directory> <test>`.
type wave []string

// wavesOf are tests and every test they wait on, in waves: each test's waits are all in waves before its own.
func wavesOf(tests []string, waits map[string][]string) ([]wave, error) {
	level := map[string]int{}
	var levelOf func(test string, above []string) (int, error)
	levelOf = func(test string, above []string) (int, error) {
		if known, isKnown := level[test]; isKnown {
			return known, nil
		}
		if slices.Contains(above, test) {
			return 0, fmt.Errorf("%s waits on itself in %s", test, productOrderPath)
		}
		most := 0
		for _, waited := range waits[test] {
			below, levelError := levelOf(waited, append(slices.Clone(above), test))
			if levelError != nil {
				return 0, levelError
			}
			most = max(most, below+1)
		}
		level[test] = most
		return most, nil
	}
	for _, test := range tests {
		if _, levelError := levelOf(test, nil); levelError != nil {
			return nil, levelError
		}
	}
	var waves []wave
	for test, at := range level {
		for len(waves) <= at {
			waves = append(waves, nil)
		}
		waves[at] = append(waves[at], test)
	}
	for _, each := range waves {
		slices.Sort(each)
	}
	return waves, nil
}

// readWaits are product-order.json's waits under root.
func readWaits(root string) (map[string][]string, error) {
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(productOrderPath)))
	if readError != nil {
		return nil, readError
	}
	var order struct {
		Waits map[string][]string `json:"waits"`
	}
	return order.Waits, json.Unmarshal(contents, &order)
}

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
func (runs *run) builds(tests []string, waits map[string][]string) ([]*build, error) {
	waves, wavesError := wavesOf(tests, waits)
	if wavesError != nil {
		return nil, wavesError
	}
	var found []*build
	for _, each := range waves {
		for _, test := range each {
			directory, _, _ := strings.Cut(test, " ")
			if compileError := runs.compile(directory); compileError != nil {
				return nil, compileError
			}
		}
		built := make([][]*build, len(each))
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
func (runs *run) test(named string) ([]*build, error) {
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
	command.Env = buildEnvironment(os.Environ(), filepath.Join(runs.folder, "products"))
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
	builds, readError := buildsOf(file, runs.root, directory, runs.tracked)
	return builds, errors.Join(readError, file.Close())
}

// buildEnvironment is environment with products as the one build cache its process knows.
func buildEnvironment(environment []string, products string) []string {
	kept := slices.DeleteFunc(slices.Clone(environment), func(each string) bool {
		return strings.HasPrefix(each, "ADAMIC_BUILD_") || strings.HasPrefix(each, "PWD=")
	})
	return append(kept, "ADAMIC_BUILD_CACHE_DIR="+products)
}
