package build_floor

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

// A Floor judges the units of one checkout. A test unit whose sources build or run another package outside its key at
// run time keys on its whole tree: a unit's key holds the files its test binary compiles, its declared reads and its
// declared compilers' closures, and a test that runs `go test -c` on a package none of those hold passes stale when
// that package's files move. The walker (build_sites) reads each package directory of the unit's closure and finds
// every build and exec site in the Go files it compiles, resolved as far as the source says; a Go file the closure
// only embeds is bytes in the binary, never run there, and is read as a file of the key, not walked. The floor judges
// each site against the unit's key:
//
//  1. A site the walker reads whole, every role it needs, whose build the key doesn't hold keys the unit wide.
//  2. Every other site that keys nothing it can name (a build or go run it can't read, a script that runs go, an
//     interpreter on code it can't read, an exec it can't name) is shadowed while the baseline holds it: today's
//     residue, by package, function and call hash. A site the baseline doesn't hold keys wide at once, so a new one
//     fails closed from the day it lands.
//  3. A build is covered when what it compiles is the unit's: the unit itself, a package of its closure (not for a
//     test build, since a closure package's test files sit in no key but its own), a declared compiler or a package in
//     a declared compiler's closure, a package under a submodule the unit reads whole, or a package or file every file
//     of which the key reads, its imports covered the same way. A product BuiltElsewhere names is covered only when its
//     owner is the unit or a declared compiler: its test sits in the owner's own _test.go.
//  4. A product's Inputs.Files is covered when every path a test gives it, each a constant, has each tracked file at or
//     below it in the key: the product is built from them, so the unit reads them through it. A path the walker
//     can't read as a constant is residue of its own class, held only from the baseline's productInputSites: it keys
//     nothing, and sits in the verdict's Held, so no unit with one reuses until a whole traced run of it reads nothing
//     outside its key.
//  5. A script the test runs from the tree is read: one that runs go keys wide, and a path naming no tracked file is a
//     tool, judged as one.
//  6. A site the baseline rules by hand is shadowed whatever the walker read, while every package its row says the
//     site's listing reads is in the unit's closure or a declared compiler's. A row that names a package neither holds,
//     or names none, keys the unit wide and says which.
//
// A Floor is safe for concurrent use. It keeps what it read of a package directory, by the directory and its files'
// values, so the units of a checkout read each directory once.
type Floor struct {
	checkout Checkout
	baseline Baseline

	mutex   sync.Mutex
	modules map[string]string
	walked  map[string]*build_sites.Reading
	// imports are what each package directory's files import, by the name walked holds its reading under.
	imports map[string][]fileImport
}

// New is the floor of a checkout under a baseline.
func New(checkout Checkout, baseline Baseline) *Floor {
	return &Floor{
		checkout: checkout,
		baseline: baseline,
		modules:  map[string]string{},
		walked:   map[string]*build_sites.Reading{},
		imports:  map[string][]fileImport{},
	}
}

// Judge is a unit's verdict. A floor that can't read what it needs keys the unit wide, naming why, and never fails the
// key: unknown is wide.
func (floor *Floor) Judge(unit Unit) Verdict {
	verdict, judgeError := floor.judge(unit)
	if judgeError != nil {
		unread := Site{
			Package: unit.Package,
			Call:    "the floor",
			Why:     "couldn't read the unit's sources: " + judgeError.Error(),
		}
		return Verdict{Wide: []Site{unread}, RunsGo: []Site{unread}}
	}
	return verdict
}

func (floor *Floor) judge(unit Unit) (Verdict, error) {
	module, moduleError := floor.moduleAt(".")
	if moduleError != nil {
		return Verdict{}, moduleError
	}
	if module == "" {
		return Verdict{}, fmt.Errorf("the checkout's root holds no go.mod naming its module")
	}
	judgment := &unitJudge{
		floor:               floor,
		unit:                unit,
		module:              module,
		directory:           path.Clean(unit.Directory),
		closureDirectories:  map[string]bool{},
		compilerDirectories: map[string]bool{},
		read:                map[string]bool{},
		covered:             map[string]string{},
		scripts:             map[string]bool{},
		packages:            map[string]bool{},
	}
	for _, importPath := range unit.Packages {
		judgment.packages[importPath] = true
	}
	goFilesByDirectory := map[string][]string{}
	for _, file := range unit.Closure {
		judgment.read[file] = true
		judgment.closureDirectories[path.Dir(file)] = true
		if strings.HasSuffix(file, ".go") && !slices.Contains(unit.Unrun, file) {
			goFilesByDirectory[path.Dir(file)] = append(goFilesByDirectory[path.Dir(file)], file)
		}
	}
	for _, file := range unit.Reads {
		judgment.read[file] = true
	}
	judgment.gitlinks = unit.Gitlinks
	for _, importPath := range unit.Compilers {
		judgment.compilerDirectories[strings.TrimPrefix(strings.TrimPrefix(importPath, module), "/")] = true
	}
	readings, walkError := floor.walkDirectories(goFilesByDirectory)
	if walkError != nil {
		return Verdict{}, walkError
	}
	verdict := Verdict{Wide: []Site{}, Shadowed: []Site{}, Flags: []FlagReading{}, RunsGo: []Site{}}
	for _, directory := range slices.Sorted(maps.Keys(readings)) {
		reading := readings[directory]
		for _, site := range reading.Sites {
			where := Site{
				Package:  reading.ImportPath,
				File:     path.Join(directory, site.File),
				Line:     site.Line,
				Function: site.Function,
				Call:     site.Call,
				CallHash: site.CallHash,
			}
			for _, flag := range site.Flags {
				if flag.Name == "-overlay" || flag.Name == "-modfile" {
					verdict.Flags = append(verdict.Flags, FlagReading{
						Package: reading.ImportPath,
						File:    where.File,
						Line:    site.Line,
						Flag:    flag.Name,
						Value:   valueText(flag.Value),
						InKey:   judgment.flagInKey(site, flag.Value),
					})
				}
			}
			why := judgment.judge(site)
			if runs := judgment.runsGo(site, why); runs != "" {
				runsSite := where
				runsSite.Why = runs
				verdict.RunsGo = append(verdict.RunsGo, runsSite)
			}
			listed := ""
			if why != "" {
				_, ruled := floor.baseline.ruling(reading.ImportPath, site)
				switch {
				case ruled:
					listed = "ruled"
				case floor.baseline.Holds(reading.ImportPath, site):
					listed = "held"
				case floor.baseline.Shadows(reading.ImportPath, site):
					listed = "shadowed"
				}
			}
			verdict.Every = append(verdict.Every, JudgedSite{Site: site, File: where.File, Why: why, Listed: listed})
			if why == "" {
				continue
			}
			where.Why = why
			ruling, ruled := floor.baseline.ruling(reading.ImportPath, site)
			refused := ""
			if ruled {
				refused = judgment.refusedRuling(ruling)
			}
			switch {
			case ruled && refused == "":
				where.Why += "; ruled by hand: " + ruling.Why
				verdict.Shadowed = append(verdict.Shadowed, where)
			case ruled:
				where.Why += "; ruled by hand, but the ruling is refused: " + refused
				verdict.Wide = append(verdict.Wide, where)
			case siteReadWhole(site):
				verdict.Wide = append(verdict.Wide, where)
			case floor.baseline.Holds(reading.ImportPath, site):
				verdict.Held = append(verdict.Held, where)
			case floor.baseline.Shadows(reading.ImportPath, site):
				verdict.Shadowed = append(verdict.Shadowed, where)
			default:
				where.Why += "; a site the floor can't read that its baseline doesn't hold"
				verdict.Wide = append(verdict.Wide, where)
			}
		}
	}
	for _, imported := range slices.Compact(slices.Sorted(slices.Values(judgment.outside))) {
		verdict.RunsGo = append(verdict.RunsGo, Site{
			Package: unit.Package,
			Call:    "a build",
			Why:     "it builds a package its key reads by a declared read, which imports " + imported,
		})
	}
	verdict.Read = slices.Sorted(maps.Keys(judgment.scripts))
	return verdict, nil
}

// siteReadWhole says whether the walker read every role of a site the floor judges: a build's module and targets, an
// owner, a go command's directory and targets, each path a product's Inputs.Files is given. Only such a site is read
// whole, and widens on its own. An exec of anything but go is never read whole, since what it runs is the program's
// own.
func siteReadWhole(site build_sites.Site) bool {
	if site.Unknown != "" {
		return false
	}
	switch site.Kind {
	case "Build", "Exports":
		if !site.Module.Known {
			return false
		}
	case "Owner":
		return site.Owner.Known
	case "Exec":
		if !site.Go || !site.Directory.Known {
			return false
		}
	case "Inputs":
	default:
		return false
	}
	for _, target := range site.Targets {
		if !target.Known {
			return false
		}
	}
	return true
}

// moduleAt is the module path the go.mod in directory names, "" when it holds none, read once.
func (floor *Floor) moduleAt(directory string) (string, error) {
	cleaned := path.Clean(directory)
	floor.mutex.Lock()
	module, found := floor.modules[cleaned]
	floor.mutex.Unlock()
	if found {
		return module, nil
	}
	content, readError := os.ReadFile(filepath.Join(floor.checkout.Root, filepath.FromSlash(cleaned), "go.mod"))
	module = ""
	switch {
	case os.IsNotExist(readError):
	case readError != nil:
		return "", readError
	default:
		for _, line := range strings.Split(string(content), "\n") {
			if rest, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
				module = strings.Trim(strings.TrimSpace(rest), `"`)
				break
			}
		}
	}
	floor.mutex.Lock()
	floor.modules[cleaned] = module
	floor.mutex.Unlock()
	return module, nil
}

// moduleOf is the module a directory sits in: the nearest directory at or above it with a go.mod, and its path.
func (floor *Floor) moduleOf(directory string) (string, string, error) {
	for current := directory; ; current = path.Dir(current) {
		module, moduleError := floor.moduleAt(current)
		if moduleError != nil {
			return "", "", moduleError
		}
		if module != "" {
			return current, module, nil
		}
		if current == "." {
			return "", "", fmt.Errorf("no go.mod at or above the checkout's root")
		}
	}
}

// walkDirectories is each directory's reading, walked in import order, each taken from what the floor read before when
// the directory's files hold the same values. A directory another imports is walked without its test files, as go
// builds an imported package, and the unit's own, whose tests its binary compiles, is walked with them apart: a test
// imports a helper that imports the package under test, and that is no cycle. An import of one of the tree's own
// modules that the closure doesn't hold is an error, asked of every directory before any is walked (missingImport),
// since a reading is remembered by its directory's files alone: made without the import, it would be handed to a unit
// that holds it, and made with it, to one that doesn't. So a unit's verdict is the same whatever the floor judged
// before it. The sinks' own packages are walked for what their callers import and never returned: their execs are what
// a site's call runs, judged at the site, so reading them would judge every build as their own.
func (floor *Floor) walkDirectories(
	goFilesByDirectory map[string][]string,
) (map[string]*build_sites.Reading, error) {
	directories := map[string]*closureDirectory{}
	byImportPath := map[string]string{}
	treeModules, treeModulesError := floor.treeModules()
	if treeModulesError != nil {
		return nil, treeModulesError
	}
	for directory, files := range goFilesByDirectory {
		module, modulePath, moduleError := floor.moduleOf(directory)
		if moduleError != nil {
			return nil, moduleError
		}
		importPath := modulePath
		if directory != module {
			importPath = modulePath + "/" + strings.TrimPrefix(directory, module+"/")
		}
		held := &closureDirectory{importPath: importPath, values: map[string]string{}}
		for _, file := range files {
			value, valueError := floor.checkout.Value(file)
			if valueError != nil {
				return nil, fmt.Errorf("read %s: %w", file, valueError)
			}
			held.values[path.Base(file)] = value
		}
		directories[directory] = held
		byImportPath[importPath] = directory
		treeModules[modulePath] = true
	}
	if missingError := floor.missingImport(directories, byImportPath, treeModules); missingError != nil {
		return nil, missingError
	}
	walked := map[string]*build_sites.Reading{}
	var walk func(directory string, tests bool, trail []string) (*build_sites.Reading, error)
	walk = func(directory string, tests bool, trail []string) (*build_sites.Reading, error) {
		held := directories[directory]
		names, step := held.files(tests), directory
		if len(names) > len(held.files(false)) {
			step += " with its tests"
		}
		if done, found := walked[step]; found {
			return done, nil
		}
		if slices.Contains(trail, step) {
			return nil, fmt.Errorf("an import cycle through %s", strings.Join(append(trail, step), " → "))
		}
		// A directory is named by its files alone: within one checkout a directory's imports are the closure's
		// directories, the same for every unit, since an import the closure leaves out is an error.
		local := held.remembered(directory, names)
		floor.mutex.Lock()
		kept, found := floor.walked[local]
		floor.mutex.Unlock()
		if found {
			walked[step] = kept
			return kept, nil
		}
		imported := map[string]*build_sites.Reading{}
		for _, name := range names {
			imports, importsError := fileImports(
				filepath.Join(floor.checkout.Root, filepath.FromSlash(directory), name),
			)
			if importsError != nil {
				return nil, importsError
			}
			for _, importPath := range imports {
				other, known := byImportPath[importPath]
				if !known || other == directory || imported[importPath] != nil {
					continue
				}
				reading, walkError := walk(other, false, append(trail, step))
				if walkError != nil {
					return nil, walkError
				}
				imported[importPath] = reading
			}
		}
		files := map[string][]byte{}
		for _, name := range names {
			content, readError := os.ReadFile(filepath.Join(floor.checkout.Root, filepath.FromSlash(directory), name))
			if readError != nil {
				return nil, readError
			}
			files[name] = content
		}
		reading, walkError := build_sites.Walk(held.importPath, files, imported)
		if walkError != nil {
			return nil, fmt.Errorf("%s: %w", directory, walkError)
		}
		floor.mutex.Lock()
		floor.walked[local] = reading
		floor.mutex.Unlock()
		walked[step] = reading
		return reading, nil
	}
	readings := map[string]*build_sites.Reading{}
	for _, directory := range slices.Sorted(maps.Keys(directories)) {
		reading, walkError := walk(directory, true, nil)
		if walkError != nil {
			return nil, walkError
		}
		if !isSinkPackage(directories[directory].importPath) {
			readings[directory] = reading
		}
	}
	return readings, nil
}
