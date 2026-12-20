package build_floor

// Scaffold for #na6sav9, never landed: the tool sites the floor covers by their program's name, and what each
// argument names in the checkout against the unit's key.

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

// A ToolArgument is one argument of a tool site as the measure reads it.
type ToolArgument struct {
	// Text is the argument as the walker read it: its constant, or its constant tail.
	Text string
	// Kind is "unread" (no constant and no tail), "word" (names no tracked path), "file" or "directory" (names a
	// tracked one), or "tail" (a constant tail whose base can't be known, matched against every tracked path).
	Kind string
	// Paths are the tracked paths it names, from the root.
	Paths []string
	// Held says the key reads every tracked file it names; HeldFiles and Files count them for a directory.
	Held      bool
	HeldFiles int
	Files     int
	// Note says how it was resolved.
	Note string
}

// A ToolSite is an exec the floor covers by its program's name.
type ToolSite struct {
	Site      Site
	Program   string
	Through   []string
	Arguments []ToolArgument
}

// pathPrefixes are the flag prefixes a path can follow in one argument, longest first.
var pathPrefixes = []string{"-isystem", "-iquote", "-include", "-I", "-L", "-o"}

// ToolSites are the unit's exec sites whose program the floor names and covers by name (no go, no script, no
// interpreter, nothing unread), and how many named-tool execs the walker left unread (Unknown set), which stay residue.
func (floor *Floor) ToolSites(unit Unit) ([]ToolSite, int, error) {
	module, moduleError := floor.moduleAt(".")
	if moduleError != nil {
		return nil, 0, moduleError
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
	goFilesByDirectory := map[string][]string{}
	for _, file := range unit.Closure {
		judgment.read[file] = true
		judgment.closureDirectories[path.Dir(file)] = true
		if strings.HasSuffix(file, ".go") && !slices.Contains(unit.Embedded, file) {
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
		return nil, 0, walkError
	}
	tracked := map[string]bool{}
	for _, file := range floor.checkout.Tracked {
		tracked[file] = true
	}
	sites := []ToolSite{}
	unread := 0
	for _, directory := range slices.Sorted(maps.Keys(readings)) {
		reading := readings[directory]
		for _, site := range reading.Sites {
			if site.Kind != "Exec" || site.Go || !site.Program.Known || site.Program.Built || site.Program.Self {
				continue
			}
			name := site.Program.Text
			if name == "go" || strings.HasSuffix(name, "/go") || isScriptPath(name) || interpreters[name] ||
				interpreters[path.Base(name)] {
				continue
			}
			if site.Unknown != "" {
				unread++
				continue
			}
			if judgment.judge(site) != "" {
				continue
			}
			held := ToolSite{
				Site: Site{
					Package:  reading.ImportPath,
					File:     path.Join(directory, site.File),
					Line:     site.Line,
					Function: site.Function,
					Call:     site.Call,
					CallHash: site.CallHash,
				},
				Program: name,
				Through: site.Through,
			}
			bases, unreadDirectory := judgment.execDirectory(site.Directory)
			// A test runs in its unit's directory; the floor's other candidates (the root, a module's) are where a
			// TestMain might move it, and the measure reads arguments where the test runs.
			if site.Directory.Known && site.Directory.Text == "" {
				bases = []string{judgment.directory}
			}
			for _, argument := range site.Arguments {
				held.Arguments = append(held.Arguments, judgment.toolArgument(argument, bases, unreadDirectory, tracked))
			}
			sites = append(sites, held)
		}
	}
	return sites, unread, nil
}

// toolArgument reads one argument against the checkout and the key.
func (judgment *unitJudge) toolArgument(
	argument build_sites.Value,
	bases []string,
	unreadDirectory string,
	tracked map[string]bool,
) ToolArgument {
	if !argument.Known && !argument.Tail {
		return ToolArgument{Text: valueText(argument), Kind: "unread", Note: argument.Why}
	}
	candidates := []string{argument.Text}
	if argument.Known && strings.HasPrefix(argument.Text, "-") {
		candidates = nil
		if _, value, found := strings.Cut(argument.Text, "="); found {
			candidates = append(candidates, value)
		}
		for _, prefix := range pathPrefixes {
			if rest, found := strings.CutPrefix(argument.Text, prefix); found && rest != "" {
				candidates = append(candidates, rest)
				break
			}
		}
	}
	result := ToolArgument{Text: argument.Text, Kind: "word"}
	if argument.Tail {
		result.Kind = "tail"
		result.Note = "a constant tail under a base the walker can't read"
		tail := strings.TrimPrefix(path.Clean(argument.Text), "./")
		for _, file := range judgment.floor.checkout.Tracked {
			if file == tail || strings.HasSuffix(file, "/"+tail) {
				result.Paths = append(result.Paths, file)
			}
		}
		judgment.holdPaths(&result, tracked)
		return result
	}
	if unreadDirectory != "" {
		result.Note = "the exec's directory can't be read: " + unreadDirectory
		return result
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		for _, base := range bases {
			resolved := path.Clean(candidate)
			if !path.IsAbs(candidate) {
				resolved = path.Clean(path.Join(base, candidate))
			} else if root := path.Clean(judgment.floor.checkout.Root); strings.HasPrefix(resolved, root+"/") {
				resolved = strings.TrimPrefix(resolved, root+"/")
			} else {
				continue
			}
			if resolved == ".." || strings.HasPrefix(resolved, "../") || slices.Contains(result.Paths, resolved) {
				continue
			}
			if tracked[resolved] || resolved == "." || judgment.trackedDirectory(resolved) {
				result.Paths = append(result.Paths, resolved)
			}
		}
	}
	if len(result.Paths) > 0 {
		result.Note = "resolved against " + strings.Join(bases, ", ")
		judgment.holdPaths(&result, tracked)
	}
	return result
}

// trackedDirectory says some tracked file lies below directory.
func (judgment *unitJudge) trackedDirectory(directory string) bool {
	for _, file := range judgment.floor.checkout.Tracked {
		if strings.HasPrefix(file, directory+"/") {
			return true
		}
	}
	return false
}

// holdPaths fills an argument's kind and whether the key reads every tracked file its paths name.
func (judgment *unitJudge) holdPaths(result *ToolArgument, tracked map[string]bool) {
	if len(result.Paths) == 0 {
		return
	}
	directory := false
	for _, named := range result.Paths {
		if tracked[named] {
			result.Files++
			if judgment.reads(named) {
				result.HeldFiles++
			}
			continue
		}
		directory = true
		for _, file := range judgment.floor.checkout.Tracked {
			if named == "." || strings.HasPrefix(file, named+"/") {
				result.Files++
				if judgment.reads(file) {
					result.HeldFiles++
				}
			}
		}
	}
	if result.Kind != "tail" {
		result.Kind = "file"
		if directory {
			result.Kind = "directory"
		}
	}
	result.Held = result.HeldFiles == result.Files
}
