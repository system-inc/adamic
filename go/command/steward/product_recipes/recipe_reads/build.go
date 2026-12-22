// Package recipe_reads hears what each product's build reads and holds it to what the product's recipe declares. It is
// the reading and the judging: the overlay a test is built with to be heard (overlay.go), the builds its log says
// (build.go), the product tests that lead to a recipe (usage.go), the controls a run is believed by (control.go) and a
// recipe's answer (answer.go). cmd/cover runs it.
package recipe_reads

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

// A Build is one product's build as its test log says it: its key, what it declares and the functions that asked for
// it. A module is named by the graph it's chosen in, and the graph is one of Modules by itself, as the key holds both.
type Build struct {
	Window    string   `json:"window"`
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Files     []string `json:"files"`
	Flags     []string `json:"flags"`
	Toolchain []string `json:"toolchain"`
	Modules   []string `json:"modules"`
	Askers    []string `json:"askers"`
	// products are the other products it asked for or read while it was built, by key, each with the line that did.
	products map[string]string
	// undeclared are the tracked files it read and doesn't declare, by file, each with the line that read it.
	undeclared map[string]string
	// apart are those read for something else's key (apartReaders), by file, each with what for.
	apart map[string]string
	// before are the tracked files its test read before it asked for the build, and it doesn't declare, each with the
	// line that read it.
	before map[string]string
	// heard are the tracked files it read, declared or not.
	heard map[string]bool
}

// apartReaders are functions whose reads no product is made from, though a build's goroutine makes them, each with why
// they do no harm, which every answer says of a file: a name is added here only with a reason that holds. The products
// they look up aren't what a build is made from either. identity runs once a process, inside whichever build first
// asks, and hashes the oracle's sources and three runtime archives' keys into its result cache's key. The kit runs
// under ADAMIC_GATE_UNCACHED=1, as the suite does, so nothing is taken from that cache. productResolved spells a path
// by each product the process has met so far, whichever build it met it in, and opens nothing in one. A build that is
// made from a product one of them looked up is heard to ask for it too, since the kit has a runtime archive looked at
// each time it's asked for (KitPatches).
var apartReaders = map[string]string{
	"go/tests/oracle.identity": "to key the oracle's cache of results, which this run leaves off, so nothing built " +
		"holds them",
	"go/compiler/build_cache.productResolved": "to spell a path by a product already met, and opened nothing in it",
}

// declares says files, a product's declared paths, hold relative: by its own name or by a folder above it.
func (built *Build) declares(relative string) bool {
	return slices.ContainsFunc(built.Files, func(declared string) bool {
		return relative == declared || strings.HasPrefix(relative, strings.TrimSuffix(declared, "/")+"/")
	})
}

// lacks is what other's key holds that built's doesn't, "" when built holds it: by its key, as
// build_cache.HoldingProducts writes it in a flag, or by declaring itself everything other does and its name, which a
// product moves to be built anew from the same files. A key says nothing of a product its build reads, so what built
// lacks can change other and leave built standing.
func (built *Build) lacks(other *Build) string {
	if slices.Contains(built.Flags, "product "+other.Name+" "+other.Key) {
		return ""
	}
	var lacking []string
	for _, each := range []struct {
		kind    string
		theirs  []string
		isTheir func(one string) bool
	}{
		{"name", []string{other.Name}, func(one string) bool {
			return one == built.Name || slices.Contains(built.Flags, one)
		}},
		{"file", other.Files, built.declares},
		{"flag", other.Flags, func(one string) bool { return slices.Contains(built.Flags, one) }},
		{"tool", other.Toolchain, func(one string) bool { return slices.Contains(built.Toolchain, one) }},
		{"module", other.Modules, func(one string) bool { return slices.Contains(built.Modules, one) }},
	} {
		without := slices.DeleteFunc(slices.Clone(each.theirs), each.isTheir)
		if len(without) > 0 {
			first, _, _ := strings.Cut(without[0], "\n")
			lacking = append(lacking, fmt.Sprintf("%s, such as %.80q", counted(len(without), each.kind), first))
		}
	}
	return strings.Join(lacking, ", and ")
}

// productPlace matches what a run's cache keeps of a product by its key: its folder, and what is in it.
var productPlace = regexp.MustCompile(`^local/([0-9a-f]{64})(/.*)?$`)

const (
	opensLine = "getenv ADAMIC_BUILD_OPENS "
	askedLine = "getenv ADAMIC_BUILD_ASKED "
	// keyLabel labels the goroutine that hashes a product's declared files for its key.
	keyLabel = "key"
)

// BuildsOf are the builds log says, the test log of one test's process in directory, a package's from root, each with
// what it read of tracked and of the products kept in the cache at products. A read in a build the log never opened is
// an error: the labels and the log disagree, and a read would go by unheard.
func BuildsOf(
	log io.Reader,
	root string,
	directory string,
	tracked map[string]bool,
	products string,
) ([]*Build, error) {
	var builds []*Build
	opened := map[string]*Build{}
	waiting := map[string]map[string]string{}
	working := path.Join(root, directory)
	label, test, site := "", "", ""
	lines := bufio.NewReader(log)
	for {
		line, readError := lines.ReadString('\n')
		if readError != nil && !errors.Is(readError, io.EOF) {
			return nil, readError
		}
		if line == "" {
			return builds, nil
		}
		if !strings.HasSuffix(line, "\n") {
			return nil, fmt.Errorf("the log of a test in %s was cut at %q", directory, line)
		}
		line = strings.TrimSuffix(line, "\n")
		kind, name, _ := strings.Cut(line, " ")
		switch {
		case kind == "in":
			parts := strings.SplitN(name, "\t", 3)
			if len(parts) != 3 {
				return nil, fmt.Errorf("the log of a test in %s says %q, want a build, a test and a site", directory,
					line)
			}
			label, test, site = parts[0], parts[1], parts[2]
		case strings.HasPrefix(line, opensLine):
			built := &Build{
				undeclared: map[string]string{},
				apart:      map[string]string{},
				before:     map[string]string{},
				heard:      map[string]bool{},
				products:   map[string]string{},
			}
			if decodeError := json.Unmarshal([]byte(line[len(opensLine):]), built); decodeError != nil {
				return nil, decodeError
			}
			if asked := opened[built.Window]; asked != nil {
				built.before = asked.before
			}
			opened[built.Window] = built
			builds = append(builds, built)
		case strings.HasPrefix(line, askedLine):
			asked := &Build{before: map[string]string{}}
			if decodeError := json.Unmarshal([]byte(line[len(askedLine):]), asked); decodeError != nil {
				return nil, decodeError
			}
			for reader, files := range waiting {
				for relative, at := range files {
					if related(test, reader) && !asked.declares(relative) {
						asked.before[relative] = at
					}
				}
			}
			opened[asked.Window] = asked
		case kind == "chdir":
			working = resolved(working, name)
		case kind == "open" || kind == "stat":
			place := resolved(working, name)
			if kept, inCache := strings.CutPrefix(place, products+"/"); inCache {
				found := productPlace.FindStringSubmatch(kept)
				built := opened[label]
				if found != nil && built != nil && built.products != nil && found[1] != built.Key &&
					built.products[found[1]] == "" && apartFrom(site) == "" {
					built.products[found[1]] = readAt(site, root)
				}
				continue
			}
			relative, inTree := strings.CutPrefix(place, root+"/")
			if !inTree || !tracked[relative] || label == keyLabel {
				continue
			}
			if label == "" {
				// build_cache reads go.mod to find the tree's root, for itself.
				if strings.HasPrefix(site, "go/compiler/build_cache.") {
					continue
				}
				if waiting[test] == nil {
					waiting[test] = map[string]string{}
				}
				if waiting[test][relative] == "" {
					waiting[test][relative] = readAt(site, root)
				}
				continue
			}
			built := opened[label]
			if built == nil || built.heard == nil {
				return nil, fmt.Errorf("the log of a test in %s reads %s in build %s, which it never opened", directory,
					relative, label)
			}
			built.heard[relative] = true
			if built.declares(relative) {
				continue
			}
			if why := apartFrom(site); why != "" {
				built.apart[relative] = why
			} else if built.undeclared[relative] == "" {
				built.undeclared[relative] = readAt(site, root)
			}
		}
	}
}

// resolved is name from working, as the test's process has it.
func resolved(working string, name string) string {
	if path.IsAbs(name) {
		return path.Clean(name)
	}
	return path.Join(working, name)
}

// related says one of two tests is the other, or runs inside it.
func related(asker string, reader string) bool {
	return asker != "" && reader != "" &&
		(asker == reader || strings.HasPrefix(asker, reader+"/") || strings.HasPrefix(reader, asker+"/"))
}

// apartFrom is what a read through site is for when one of apartReaders makes it, "" when none does.
func apartFrom(site string) string {
	for _, frame := range strings.Split(site, ";") {
		function, _, _ := strings.Cut(frame, " ")
		for reader, why := range apartReaders {
			if inFunction(function, reader) {
				return why
			}
		}
	}
	return ""
}

// readAt is the line of site that asked for a read, from root: the nearest that isn't the loader's or build_cache's,
// which read what they are told to, or the nearest of all.
func readAt(site string, root string) string {
	nearest := ""
	for _, frame := range strings.Split(strings.TrimSuffix(site, ";"), ";") {
		function, line, _ := strings.Cut(frame, " ")
		line = strings.TrimPrefix(strings.TrimPrefix(line, root+"/"), modulePath)
		if nearest == "" {
			nearest = line
		}
		if !strings.HasPrefix(function, "go/compiler/load.") &&
			!strings.HasPrefix(function, "go/compiler/build_cache.") {
			return line
		}
	}
	return nearest
}

// inFunction says frame, a function as a stack names it, is name, as `<package's directory>.<function>` with
// `Type.Method` for a method, or a closure written in it. An external test package's is its directory's. A closure in
// an inlined function is named by its caller and then by the function, so either may be name.
func inFunction(frame string, name string) bool {
	slash := strings.LastIndex(frame, "/") + 1
	directory, called, _ := strings.Cut(frame[slash:], ".")
	parts := strings.Split(strings.ReplaceAll(called, "[...]", ""), ".")
	if receiver, isPointer := strings.CutPrefix(parts[0], "(*"); isPointer {
		parts[0] = strings.TrimSuffix(receiver, ")")
	}
	wanted, inDirectory := strings.CutPrefix(name, frame[:slash]+strings.TrimSuffix(directory, "_test")+".")
	if !inDirectory {
		return false
	}
	if len(parts) > 1 && !isClosurePart(parts[1]) && (wanted == parts[0]+"."+parts[1] || wanted == parts[1]) {
		return true
	}
	return wanted == parts[0]
}

// isClosurePart says part is one go names a closure or a wrapper by, `func1`, `gowrap1`, `1` or nothing among them.
func isClosurePart(part string) bool {
	return strings.Trim(strings.TrimPrefix(strings.TrimPrefix(part, "func"), "gowrap"), "0123456789") == ""
}
