// Package wide_packages finds the packages whose tests run again on every change. A test's key holds what the test is
// built from, and what it starts as far as the build floor (unit_key/build_floor) can read that from the source. A
// start it can't read could be of anything in the tree, so the package is keyed on the whole tree: safe, and run again
// by a change to any file at all. Nothing else says so, since the package's tests pass all the same.
package wide_packages

import (
	"errors"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// anyInputs stands for the tools and the gate's inputs a key holds, which the floor doesn't read.
const anyInputs = "any"

// howToWriteIt is how a call is written so the floor reads it, in what a finding tells its reader.
const howToWriteIt = `The floor reads a start whose program is named in the call that makes it:
  - a tool by its name: runToExit(test, nil, "node", ...)
  - a product, as the function that builds it returns it
  - a path that ends in a written name: filepath.Join(directory, "program")
A shell's or node's code or script is written there too. The floor follows a helper's program and its arguments to each
call of the helper, and no further than a parameter, a loop's variable or a name given a value twice. For a program a
helper built, go/compiler/native's harnessRun names it once for every caller.
If a call can't be written so, add its package to runsOnEveryChange in this package's test, and say why there. That only
costs runs.`

// A Package is one package of the tree with tests, as the floor reads it: the starts whose program it can't tell from
// the source, or why the package couldn't be read at all, by a fault of the machine or of the tree's own files.
type Package struct {
	ImportPath string
	Unread     []build_floor.Site
	Failed     error
}

// Read is every package with tests of the tree at root, as the floor reads each, by import path.
func Read(root string, run unit_key.Runner) ([]Package, error) {
	policy, policyError := unit_key.OwnPolicy(root)
	if policyError != nil {
		return nil, policyError
	}
	keyer, openError := unit_key.Open(root, run, policy)
	if openError != nil {
		return nil, openError
	}
	shared := unit_key.Shared{
		Floor:      unit_key.FloorNone,
		Tools:      map[string]string{anyInputs: anyInputs},
		GateInputs: anyInputs,
	}
	importPaths := keyer.Packages()
	packages := make([]Package, len(importPaths))
	turns := make(chan struct{}, runtime.GOMAXPROCS(0))
	var reading sync.WaitGroup
	for index, importPath := range importPaths {
		reading.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath})
			packages[index] = packageOf(importPath, result.BuildSites.Wide, keyError)
		})
	}
	reading.Wait()
	return packages, nil
}

// packageOf is the package at importPath by the sites that key it wide and the error of making its key. A site with no
// file is the floor's own word that it couldn't read the package's sources, which is a failure and no start.
func packageOf(importPath string, wide []build_floor.Site, failed error) Package {
	read := Package{ImportPath: importPath, Failed: failed}
	for _, site := range wide {
		if site.File == "" {
			read.Failed = errors.Join(read.Failed, errors.New(site.Why))
			continue
		}
		read.Unread = append(read.Unread, site)
	}
	return read
}

// Findings is what is wrong with packages, a finding each, none when nothing is: every package that couldn't be read,
// every start the floor can't read, with the packages it runs on every change, and every package excused that needs no
// excuse. excused is why each package it names runs on every change all the same, by import path. It excuses no package
// that couldn't be read, since nothing then says what the package does.
func Findings(packages []Package, excused map[string]string) []string {
	findings := []string{}
	places := []string{}
	runsAgain := map[string][]string{}
	needed := map[string]bool{}
	for _, each := range packages {
		if each.Failed != nil {
			findings = append(findings, fmt.Sprintf(
				"%s couldn't be read, so nothing here says whether every change would run it again. "+
					"This is a fault of the machine or of a file, and no excuse answers it: %v",
				each.ImportPath,
				each.Failed,
			))
		}
		if len(each.Unread) == 0 && each.Failed == nil {
			continue
		}
		needed[each.ImportPath] = true
		if strings.TrimSpace(excused[each.ImportPath]) != "" {
			continue
		}
		for _, site := range each.Unread {
			place := site.String()
			if _, seen := runsAgain[place]; !seen {
				places = append(places, place)
			}
			runsAgain[place] = append(runsAgain[place], each.ImportPath)
		}
	}
	for _, place := range places {
		findings = append(findings, fmt.Sprintf(
			"%s\nThe build floor can't read this, so a change to any file would run %s again.",
			place,
			strings.Join(runsAgain[place], ", "),
		))
	}
	if len(places) > 0 {
		findings = append(findings, howToWriteIt)
	}
	for _, importPath := range slices.Sorted(maps.Keys(excused)) {
		if !needed[importPath] {
			findings = append(findings, fmt.Sprintf(
				"%s is excused for running on every change, and it doesn't: take it off the list",
				importPath,
			))
		}
	}
	return findings
}
