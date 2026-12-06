package compiler_census

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/system-inc/adamic/internal/json_format"
)

// MapPath is the compiler map the gate's readers take (the gate tools' run.py, the merge queue's planner, loom
// tree-checks): which compiler packages each package's tests depend on, so a change to one reruns them. Map generates
// it, and TestTheCompilerMapIsGenerated reds when the committed file isn't what Map generates.
const MapPath = "cloud/fast-gate/compiler-dependencies.json"

// DeclarationsPath is what Map takes from a hand: what no census can see, each entry with its why. Its edges are
// dependencies a test reaches at run time, which no import names (a product built ahead from another package, a fixture
// registry read from another package's test binary), and its launchers are packages that launch processes but never
// the compiler, each naming what it runs. It sits in this package's own directory, so a change to it reruns this
// package's tests, TestTheCompilerMapIsGenerated among them, with no reads line to keep.
const DeclarationsPath = "internal/compiler_census/declarations.json"

// CompilerMap is MapPath's version-1 shape: each package by directory with the directories its tests depend on, and
// the declared launchers as DeclarationsPath holds them.
type CompilerMap struct {
	Version   int                        `json:"version"`
	Packages  map[string][]string        `json:"packages"`
	Launchers map[string]json.RawMessage `json:"launchers"`
}

// declarations is DeclarationsPath's shape. A launcher is kept as written, since MapPath carries it on unchanged for
// run.py, which reads its runs and tree.
type declarations struct {
	Version   int                        `json:"version"`
	Edges     map[string]edge            `json:"edges"`
	Launchers map[string]json.RawMessage `json:"launchers"`
}

// edge is the directories a package's tests depend on at run time beyond what the census derives, and why.
type edge struct {
	Dependencies []string `json:"dependencies"`
	Why          string   `json:"why"`
}

// launcher is the part of a launcher declaration Map holds it to: what it runs and why none of it is the compiler.
// run.py holds the rest (every name it runs, its tree and each trace).
type launcher struct {
	Runs []string `json:"runs"`
	Why  string   `json:"why"`
}

// readDeclarations is content read as DeclarationsPath, refused unless it is version 1 and every entry says why: an
// edge naming at least one directory, and a launcher naming what it runs. A field the shape doesn't hold is refused
// too, so a misspelled "edges" never reads as no edges at all.
func readDeclarations(content []byte) (declarations, error) {
	var declared declarations
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&declared); decodeError != nil {
		return declarations{}, fmt.Errorf("%s: %w", DeclarationsPath, decodeError)
	}
	if declared.Version != 1 {
		return declarations{}, fmt.Errorf("%s: version %d, want 1", DeclarationsPath, declared.Version)
	}
	var problems []string
	for _, directory := range slices.Sorted(maps.Keys(declared.Edges)) {
		declaredEdge := declared.Edges[directory]
		if len(declaredEdge.Dependencies) == 0 || slices.Contains(declaredEdge.Dependencies, "") {
			problems = append(problems, "the edge of "+directory+" names no directory")
		}
		if strings.TrimSpace(declaredEdge.Why) == "" {
			problems = append(problems, "the edge of "+directory+" says no why")
		}
	}
	for _, directory := range slices.Sorted(maps.Keys(declared.Launchers)) {
		var declaredLauncher launcher
		if decodeError := json.Unmarshal(declared.Launchers[directory], &declaredLauncher); decodeError != nil {
			problems = append(problems, "the launcher "+directory+": "+decodeError.Error())
			continue
		}
		if len(declaredLauncher.Runs) == 0 {
			problems = append(problems, "the launcher "+directory+" names nothing it runs")
		}
		if strings.TrimSpace(declaredLauncher.Why) == "" {
			problems = append(problems, "the launcher "+directory+" says no why")
		}
	}
	if len(problems) > 0 {
		return declarations{}, fmt.Errorf("%s: %s", DeclarationsPath, strings.Join(problems, "; "))
	}
	return declared, nil
}

// Map is the compiler map of the repository at root, as MapPath holds it: the census (Dependencies) united over
// Platforms, less each declared launcher, with each declared edge added to its package's list, the package's entry
// made for it if the census has none (stage3/lane, a launcher whose tests read the adapted tree's product). Every
// directory the declarations name must be a package on one of Platforms, so a renamed package refuses here rather
// than keying nothing.
func Map(root string) (CompilerMap, error) {
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(DeclarationsPath)))
	if readError != nil {
		return CompilerMap{}, readError
	}
	declared, declarationsError := readDeclarations(content)
	if declarationsError != nil {
		return CompilerMap{}, declarationsError
	}
	directories, consumers := map[string]bool{}, map[string]bool{}
	for _, platform := range Platforms {
		packages, packageDirectoriesError := packageDirectories(root, platform)
		if packageDirectoriesError != nil {
			return CompilerMap{}, packageDirectoriesError
		}
		maps.Copy(directories, packages)
		dependencies, dependenciesError := dependenciesAmong(root, packages)
		if dependenciesError != nil {
			return CompilerMap{}, dependenciesError
		}
		for directory := range dependencies {
			consumers[directory] = true
		}
	}
	var problems []string
	for _, directory := range slices.Sorted(maps.Keys(declared.Launchers)) {
		if !directories[directory] {
			problems = append(problems, "the launcher "+directory+" is no package")
		}
		delete(consumers, directory)
	}
	compilerMap := CompilerMap{Version: 1, Packages: map[string][]string{}, Launchers: map[string]json.RawMessage{}}
	maps.Copy(compilerMap.Launchers, declared.Launchers)
	for directory := range consumers {
		compilerMap.Packages[directory] = slices.Clone(Compiler)
	}
	for _, directory := range slices.Sorted(maps.Keys(declared.Edges)) {
		if !directories[directory] {
			problems = append(problems, "the edge of "+directory+" is from no package")
		}
		for _, dependency := range declared.Edges[directory].Dependencies {
			if !directories[dependency] {
				problems = append(problems, "the edge of "+directory+" is to "+dependency+", no package")
			}
			if !slices.Contains(compilerMap.Packages[directory], dependency) {
				compilerMap.Packages[directory] = append(compilerMap.Packages[directory], dependency)
			}
		}
	}
	if len(problems) > 0 {
		return CompilerMap{}, fmt.Errorf("%s: %s", DeclarationsPath, strings.Join(problems, "; "))
	}
	return compilerMap, nil
}

// Encoded is compilerMap as MapPath holds it, laid out as cohere formats a .json file (json_format.Formatted), keys
// sorted and nothing escaped that JSON doesn't need escaped, so cohere leaves the written map alone.
func (compilerMap CompilerMap) Encoded() ([]byte, error) {
	return json_format.Formatted(compilerMap)
}

// mapDifferences is each package and launcher whose entry differs between committed and generated, one line each,
// sorted, for a reader who wants to know what a stale map is missing. A committed map that isn't JSON is one line
// saying so. A launcher that can't be compacted to compare is an error.
func mapDifferences(committed, generated []byte) ([]string, error) {
	var committedMap CompilerMap
	if decodeError := json.Unmarshal(committed, &committedMap); decodeError != nil {
		return []string{"the committed map isn't JSON: " + decodeError.Error()}, nil
	}
	var generatedMap CompilerMap
	if decodeError := json.Unmarshal(generated, &generatedMap); decodeError != nil {
		return []string{"the generated map isn't JSON: " + decodeError.Error()}, nil
	}
	var differences []string
	for directory := range unitedKeys(committedMap.Packages, generatedMap.Packages) {
		committedEntry, inCommitted := committedMap.Packages[directory]
		generatedEntry, inGenerated := generatedMap.Packages[directory]
		switch {
		case !inCommitted:
			differences = append(
				differences,
				fmt.Sprintf("packages: %s is missing, generated %v", directory, generatedEntry),
			)
		case !inGenerated:
			differences = append(
				differences,
				fmt.Sprintf("packages: %s isn't generated, committed %v", directory, committedEntry),
			)
		case !slices.Equal(committedEntry, generatedEntry):
			differences = append(
				differences,
				fmt.Sprintf("packages: %s is %v, generated %v", directory, committedEntry, generatedEntry),
			)
		}
	}
	for directory := range unitedKeys(committedMap.Launchers, generatedMap.Launchers) {
		committedLauncher, inCommitted := committedMap.Launchers[directory]
		generatedLauncher, inGenerated := generatedMap.Launchers[directory]
		switch {
		case !inCommitted:
			differences = append(differences, "launchers: "+directory+" is missing")
			continue
		case !inGenerated:
			differences = append(differences, "launchers: "+directory+" isn't generated")
			continue
		}
		var committedCompact bytes.Buffer
		if compactError := json.Compact(&committedCompact, committedLauncher); compactError != nil {
			return nil, fmt.Errorf("the committed launcher %s: %w", directory, compactError)
		}
		var generatedCompact bytes.Buffer
		if compactError := json.Compact(&generatedCompact, generatedLauncher); compactError != nil {
			return nil, fmt.Errorf("the generated launcher %s: %w", directory, compactError)
		}
		if !bytes.Equal(committedCompact.Bytes(), generatedCompact.Bytes()) {
			differences = append(differences, "launchers: "+directory+" differs from its declaration")
		}
	}
	sort.Strings(differences)
	if len(differences) == 0 {
		return []string{"the entries agree, so the bytes differ in their order or spacing"}, nil
	}
	return differences, nil
}

// unitedKeys is the set of keys either map holds.
func unitedKeys[Value any](first, second map[string]Value) map[string]bool {
	united := map[string]bool{}
	for key := range first {
		united[key] = true
	}
	for key := range second {
		united[key] = true
	}
	return united
}
