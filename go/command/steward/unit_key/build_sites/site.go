package build_sites

import (
	"sort"
	"strings"
)

// A Value is one argument of a site as the walker read it.
type Value struct {
	// Text is the constant value when Known; with Tail, the constant tail of a filepath.Join or path.Join whose base
	// isn't constant.
	Text  string
	Known bool // the whole value is a constant
	Tail  bool // only the trailing elements of a join are constant (Text holds them joined with "/")
	Built bool // the value is a build sink's returned path, or a join beneath one: a built binary or product directory
	Self  bool // os.Args[0] or os.Executable(): the test binary itself
	// Why is, when none of the above holds, why it can't be read, in a few words ("a struct field", "a function
	// result", "a loop variable").
	Why string
}

// A Flag is a go flag a site passes that changes what's built or run: -overlay, -modfile, -toolexec, -C, -exec.
type Flag struct {
	Name  string // "-overlay", "-modfile", "-toolexec", "-C", "-exec"
	Value Value
}

// A Site is one place a package's code builds, runs or execs something.
type Site struct {
	// File is the file's name in its package directory ("oracles.go").
	File string
	// Line is the call's line.
	Line int
	// Function is the enclosing named function: "Binary", or "Type.Method" for a method; a function literal reports the
	// named function it sits in; "" at package level.
	Function string
	// Call is the sink as written resolved to its package: "buildcache.GoTest", "buildcache.BuiltElsewhere",
	// "exec.Command", "toolchain.CommandIn", or a wrapper's "<import path>.<Function>" when the site is a call to a
	// wrapper.
	Call string
	// Kind is "Build" (a buildcache build or inputs sink), "Exports" (GoExports, GoDirectExports), "Owner"
	// (BuiltElsewhere), "Exec", "Inputs" (the paths code gives a product's Inputs.Files, each a target).
	Kind string
	// Test says the build compiles its targets' test files: GoTest, GoTestMutated, GoTestInputs, GoExports,
	// GoDirectExports; an exec of go test, go vet, or go list with -test.
	Test bool
	// Module is the module directory argument ("" Known is the repository root).
	Module Value
	// Targets are the packages or .go files built (a GoBuildIn pkg with spaces splits into several); an Inputs site's
	// are the paths it gives the product's Files, repository-relative.
	Targets []Value
	// Owner is BuiltElsewhere's owner argument ("internal/oracle TestProduct_OracleCompilingFixtures").
	Owner Value
	// Program is an exec's program.
	Program Value
	// Directory is an exec's working directory: CommandIn's argument, or the one Dir its command is given ("" Known is
	// the test's own directory).
	Directory Value
	// Go says the exec's program is go (Known "go", or a Known or Tail value whose last element is "go").
	Go bool
	// Arguments are an exec's arguments, each as read; a spread of a slice the walker can't read is one value with Why.
	Arguments []Value
	Flags     []Flag
	// Unknown is non-empty when a role the site needs can't be read, and why: the keying side keys wide on it.
	Unknown string
	// Through is, when the site came through wrappers, each wrapper call it passed, outermost first, as
	// "<file>:<line> <import path>.<Function>".
	Through []string
	// CallHash is the sha256 of the call's own source text, the site's identity apart from its line: the build floor's
	// baseline names a site by it.
	CallHash string
}

// A Reading is one package directory's reading.
type Reading struct {
	ImportPath string
	Sites      []Site
	// Wrappers are by function name; only plain functions, never methods.
	Wrappers map[string]Wrapper
	// Built holds the functions (by name) whose result is a build sink's returned path, so a caller's value of it is
	// Built.
	Built map[string]bool
	// BuiltVariables holds the package-level variables only ever assigned a Built value.
	BuiltVariables map[string]bool
	// Lists holds the functions (by name) that only return a list of constants, each with its list, so a caller's list
	// of one is read as if it were written there.
	Lists map[string][]string
	// ReachesInputs says the package imports build_cache, or a package that does, however far, so what it returns can
	// hold a product's inputs.
	ReachesInputs bool
	// OwnFiles holds the struct types the package declares, once each, with a field of their own named Files: a value
	// declared as one is no product's inputs.
	OwnFiles map[string]bool
	// Functions holds every named function's source hash: sha256 hex of its exact bytes in the file, from its doc
	// comment's end to its closing brace; methods as "Type.Method".
	Functions map[string]string
}

// A Wrapper is a function some of whose parameters reach a sink's roles: calling it is a site, resolved at the call.
type Wrapper struct {
	// Site is the sink site inside it, its parameter-fed roles left to fill.
	Site Site
	// Parameters maps a role ("Module", "Target0", "Owner", "Program", "Directory", "Arguments", "Flags") to the
	// parameter index that feeds it whole.
	Parameters map[string]int
}

const (
	BuildCacheImport = "github.com/system-inc/adamic/go/compiler/build_cache"
	ToolchainImport  = "github.com/system-inc/adamic/go/compiler/toolchain"
)

// A siteSink is a function whose call is a site: its kind, and the argument index of each role it reads, keyed as a
// wrapper's Parameters are, so a sink's call and a wrapper's are filled by one reading (fillSite).
type siteSink struct {
	kind  string
	test  bool
	roles map[string]int
	// rootModule is a sink that builds at the repository root, its module Known "".
	rootModule bool
	// fixedTarget is the one package a sink builds whatever its arguments (Adamic's ./command/adamic).
	fixedTarget string
	// targetsFrom is the first of a variadic list of packages (GoExports'), 0 when the sink has none.
	targetsFrom int
}

// siteSinks are the sinks by import path and function name. toolchain's GitCommand
// and GitCommandIn aren't here: the program they run is git, by name.
var siteSinks = map[string]map[string]siteSink{
	BuildCacheImport: {
		"GoBuild": {kind: "Build", roles: map[string]int{"Target0": 2, "Flags": 3}, rootModule: true},
		"GoTest": {
			kind:  "Build",
			test:  true,
			roles: map[string]int{"Module": 1, "Target0": 3, "Flags": 4},
		},
		"GoBuildIn": {kind: "Build", roles: map[string]int{"Module": 1, "Target0": 3, "Flags": 4}},
		"GoTestMutated": {
			kind:  "Build",
			test:  true,
			roles: map[string]int{"Module": 1, "Target0": 3, "Flags": 4},
		},
		"GoBuildInMutated": {kind: "Build", roles: map[string]int{"Module": 1, "Target0": 3, "Flags": 4}},
		"GoBuildInInputs":  {kind: "Build", roles: map[string]int{"Module": 0, "Target0": 2, "Flags": 3}},
		"GoInputs":         {kind: "Build", roles: map[string]int{"Target0": 1, "Flags": 2}, rootModule: true},
		"GoTestInputs": {
			kind:  "Build",
			test:  true,
			roles: map[string]int{"Module": 0, "Target0": 2, "Flags": 3},
		},
		"Adamic": {
			kind:        "Build",
			roles:       map[string]int{},
			rootModule:  true,
			fixedTarget: "./go/command/adamic",
		},
		"AdamicBuiltElsewhere": {
			kind:        "Build",
			roles:       map[string]int{},
			rootModule:  true,
			fixedTarget: "./go/command/adamic",
		},
		"BuiltElsewhere": {kind: "Owner", roles: map[string]int{"Owner": 3}},
		"GoExports": {
			kind:        "Exports",
			test:        true,
			roles:       map[string]int{},
			rootModule:  true,
			targetsFrom: 1,
		},
		"GoDirectExports": {
			kind:        "Exports",
			test:        true,
			roles:       map[string]int{},
			rootModule:  true,
			targetsFrom: 1,
		},
	},
	ToolchainImport: {
		"Command":          {kind: "Exec", roles: map[string]int{"Program": 0, "Arguments": 1}},
		"CommandIn":        {kind: "Exec", roles: map[string]int{"Directory": 0, "Program": 1, "Arguments": 2}},
		"CommandContextIn": {kind: "Exec", roles: map[string]int{"Directory": 1, "Program": 2, "Arguments": 3}},
	},
	"os/exec": {
		"Command":        {kind: "Exec", roles: map[string]int{"Program": 0, "Arguments": 1}},
		"CommandContext": {kind: "Exec", roles: map[string]int{"Program": 1, "Arguments": 2}},
	},
}

// builtResults are the functions whose first result is a built path without being a site: buildcache's Product and
// Get return a product's directory, which a caller's join beneath is a built file.
var builtResults = map[string]map[string]bool{BuildCacheImport: {"Product": true, "Get": true}}

// goValueFlags are the go command's flags that take a value, so the argument after one written bare is its value and
// never a target. A boolean flag is never here: listed, it would swallow the target after it, a silent false green.
var goValueFlags = map[string]bool{
	"-o": true, "-tags": true, "-run": true, "-overlay": true, "-modfile": true, "-toolexec": true, "-C": true,
	"-exec": true, "-p": true, "-asmflags": true, "-buildmode": true, "-compiler": true, "-gccgoflags": true,
	"-gcflags": true, "-installsuffix": true, "-ldflags": true, "-mod": true, "-pgo": true, "-pkgdir": true,
	"-covermode": true, "-coverpkg": true, "-skip": true, "-bench": true, "-benchtime": true, "-count": true,
	"-cpu": true, "-parallel": true, "-timeout": true, "-coverprofile": true, "-cpuprofile": true,
	"-memprofile": true, "-blockprofile": true, "-mutexprofile": true, "-outputdir": true, "-trace": true,
	"-fuzz": true, "-fuzztime": true, "-list": true, "-shuffle": true, "-vet": true, "-f": true,
}

// siteFlags are the go flags a site reports, since each changes what's built or run.
var siteFlags = map[string]bool{"-overlay": true, "-modfile": true, "-toolexec": true, "-C": true, "-exec": true}

// opaqueFlags are the flags whose value names what runs or where: one the walker can't read keys the site wide.
var opaqueFlags = map[string]bool{"-toolexec": true, "-C": true, "-exec": true}

// roleOrder is the order a site's roles are read in, so its Unknown reads the same every walk.
var roleOrder = []string{"Module", "Targets", "Owner", "Program", "Directory", "Arguments", "Flags"}

// commandRuns are the exec.Cmd methods that run a command: its Dir is read as it stands at the first of them.
var commandRuns = map[string]bool{"Run": true, "Output": true, "CombinedOutput": true, "Start": true}

// orderedRoles is a role map's roles in roleOrder, targets by their position.
func orderedRoles(roles map[string]int) []string {
	ordered := make([]string, 0, len(roles))
	for role := range roles {
		ordered = append(ordered, role)
	}
	rank := func(role string) int {
		for index, name := range roleOrder {
			if role == name || strings.HasPrefix(role, "Target") && name == "Targets" {
				return index
			}
		}
		return len(roleOrder)
	}
	sort.Slice(ordered, func(first, second int) bool {
		if rank(ordered[first]) != rank(ordered[second]) {
			return rank(ordered[first]) < rank(ordered[second])
		}
		return ordered[first] < ordered[second]
	})
	return ordered
}

func hasTargetParameter(parameters map[string]int) bool {
	for role := range parameters {
		if strings.HasPrefix(role, "Target") {
			return true
		}
	}
	return false
}

// splitTargets splits each constant target on spaces: GoBuildIn's pkg names several files that way, as go build
// takes them, and so does a GoInputs naming several packages.
func splitTargets(targets []Value) []Value {
	split := []Value{}
	for _, target := range targets {
		if !target.Known || !strings.ContainsAny(target.Text, " \t") {
			split = append(split, target)
			continue
		}
		for _, field := range strings.Fields(target.Text) {
			split = append(split, Value{Text: field, Known: true})
		}
	}
	return split
}

// whyOf is a value's reason it isn't a constant.
func whyOf(value walkValue) string {
	switch {
	case value.opaque != "":
		return value.opaque
	case value.partial:
		return "partly a parameter"
	case value.Why != "":
		return value.Why
	case value.Tail:
		return "a join whose base isn't a constant"
	case value.Built:
		return "a built path"
	case value.Self:
		return "the test binary"
	}
	return "a value it can't read"
}

// roleUnknown is the Unknown for a role that must be a constant: a module, a target, an owner.
func roleUnknown(role string, value walkValue) string {
	if value.Known && !value.partial && value.opaque == "" {
		return ""
	}
	return role + " is " + whyOf(value)
}

// programUnknown is the Unknown for an exec's program: a constant, a constant tail, a built path or the test binary is
// read, each as far as the source says.
func programUnknown(value walkValue) string {
	if (value.Known || value.Tail || value.Built || value.Self) && !value.partial && value.opaque == "" {
		return ""
	}
	return "the program is " + whyOf(value)
}

// listUnknown is the Unknown for a list as a whole: one it can't read, or one a parameter feeds part of. An exec's
// arguments it can't read are said in them, as read, so only a build's or a package list's unreadable list is Unknown
// here.
func listUnknown(role string, list walkList, exec bool) []string {
	switch {
	case list.opaque != "":
		return []string{role + " are " + list.opaque}
	case list.partial:
		return []string{role + " are partly a parameter"}
	case list.why != "" && !exec:
		if role == "the build's arguments" {
			return []string{"the build's arguments aren't a list it reads"}
		}
		return []string{role + " aren't a list it reads"}
	}
	return nil
}

// joinUnknown joins an Unknown with more, each said once, in order.
func joinUnknown(unknown string, more ...string) string {
	parts := []string{}
	if unknown != "" {
		parts = strings.Split(unknown, "; ")
	}
	for _, part := range more {
		if part != "" && !containsString(parts, part) {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "; ")
}

func containsString(values []string, value string) bool {
	for _, held := range values {
		if held == value {
			return true
		}
	}
	return false
}
