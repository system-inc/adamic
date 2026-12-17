package build_cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache/go_plan"
	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A goRequest is one go invocation a product is built by: 'go build', or 'go test -c', of packagePath in module (a
// directory of the repository, its root when empty), with arguments and environment added.
type goRequest struct {
	verb, module, output, packagePath string
	arguments, environment            []string
	mutations                         []Mutation
}

// mutated is each file the request's mutations change, by its path in the repository, with every mutation of it
// applied in order. A mutation whose Before isn't in its file exactly once is refused, since it would plant nothing
// or plant it in the wrong place.
func (request goRequest) mutated(root string) (map[string]string, error) {
	texts := map[string]string{}
	for _, mutation := range request.mutations {
		text, ok := texts[mutation.File]
		if !ok {
			content, readError := os.ReadFile(filepath.Join(root, mutation.File))
			if readError != nil {
				return nil, fmt.Errorf("mutation of %s: %w", mutation.File, readError)
			}
			text = string(content)
		}
		if count := strings.Count(text, mutation.Before); count != 1 {
			return nil, fmt.Errorf(
				"mutation of %s: %q occurs %d times, not once",
				mutation.File,
				mutation.Before,
				count,
			)
		}
		texts[mutation.File] = strings.Replace(text, mutation.Before, mutation.After, 1)
	}
	return texts, nil
}

// plan is the request's build as a go_plan.Plan, decided before its window opens, so the window holds only go and what
// the plan writes. Each read here is one the build's name key holds, so none is lost to the window: the overlay's map
// and its replacements' content (identity), the mutations' before and after strings and the files they mutate, which
// are the packages' own (Declared) or the overlay's replacements, and the outside headers' key over their include
// directories (outsideHeaders' flag). A plan that can't be made says why, and its build fails with it.
func (request goRequest) plan(root string, inputs Inputs) go_plan.Plan {
	parts, plannedError := request.planned(root, inputs)
	if plannedError != nil {
		return go_plan.Failed(plannedError.Error())
	}
	return go_plan.New(parts.command, parts.replace, parts.headers, parts.mutated)
}

func (request goRequest) planned(root string, inputs Inputs) (planParts, error) {
	program, pathError := toolchain.Path("go")
	if pathError != nil {
		return planParts{}, pathError
	}
	_, overlay, identityError := request.identity(root)
	if identityError != nil {
		return planParts{}, identityError
	}
	parts := planParts{command: go_plan.Command{
		Program:     program,
		Directory:   filepath.Join(root, request.module),
		Output:      request.output,
		Verb:        request.verb,
		Package:     request.packagePath,
		Arguments:   append(strings.Fields(request.verb), overlay.arguments...),
		Packages:    strings.Fields(request.packagePath),
		Environment: toolchain.Environment(request.environment...),
	}}
	if overlay.path != "" {
		path := overlay.path
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		content, readError := os.ReadFile(path)
		if readError != nil {
			return planParts{}, readError
		}
		var declared struct{ Replace map[string]string }
		if decodeError := json.Unmarshal(content, &declared); decodeError != nil {
			return planParts{}, fmt.Errorf("overlay %s: %w", path, decodeError)
		}
		parts.replace = declared.Replace
	}
	var outsideHeaderPlanError error
	if parts.headers, outsideHeaderPlanError = outsideHeaderPlan(root, inputs); outsideHeaderPlanError != nil {
		return planParts{}, outsideHeaderPlanError
	}
	texts, mutatedError := request.mutated(root)
	if mutatedError != nil {
		return planParts{}, mutatedError
	}
	for _, file := range slices.Sorted(maps.Keys(texts)) {
		mutation := go_plan.Mutation{File: file, Text: texts[file], Original: filepath.Join(root, file)}
		for from, to := range parts.replace {
			if !filepath.IsAbs(to) {
				to = filepath.Join(root, request.module, to)
			}
			if filepath.Clean(to) == mutation.Original {
				mutation.Pointers = append(mutation.Pointers, from)
			}
		}
		slices.Sort(mutation.Pointers)
		parts.mutated = append(parts.mutated, mutation)
	}
	return parts, nil
}

// mutationKeys are the request's mutations as its identity and key spell them: the file, then before and after
// quoted, so a changed after-string is another product.
func (request goRequest) mutationKeys() []string {
	var keys []string
	for _, mutation := range request.mutations {
		keys = append(
			keys,
			"mutation "+mutation.File+" "+strconv.Quote(mutation.Before)+" -> "+strconv.Quote(mutation.After),
		)
	}
	return keys
}

// inputs is the request's key: from the planner's index when it holds the request (precomputed), else as this process
// already computed it, else computed here under keying and remembered for the rest of the process, so a unit asking
// for one product many times keys it once, its parallel tests included: they wait on the first one's go list rather
// than each running their own. A failure isn't remembered, so the next ask tries again.
func (request goRequest) inputs() (Inputs, error) {
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		return Inputs{}, repositoryRootError
	}
	identity, overlay, identityError := request.identity(root)
	if identityError != nil {
		return Inputs{}, identityError
	}
	if inputs, ok := precomputed()[identity]; ok {
		return inputs, nil
	}
	entry, _ := computedInputs.LoadOrStore(identity, &keyedRequest{})
	keyed, isKeyedRequest := entry.(*keyedRequest)
	if !isKeyedRequest {
		// Invariant: computedInputs holds only the *keyedRequest this function stores.
		panic(fmt.Sprintf("build_cache: computedInputs holds %T", entry))
	}
	keyed.once.Do(func() {
		keying(func() { keyed.inputs, keyed.keyError = request.keyInputs(root, overlay) })
		if keyed.keyError != nil {
			computedInputs.CompareAndDelete(identity, keyed)
			return
		}
		recordInputs(identity, keyed.inputs)
	})
	return keyed.inputs, keyed.keyError
}

// identity spells the request the same from every checkout of the tree: the verb, module, package and output, each
// argument, an -overlay as the map it declares (overlayKey's flags, never the overlay file's temporary path), and each
// environment value, made portable. It names the request in the planner's index and in this process's memo.
func (request goRequest) identity(root string) (string, overlayKey, error) {
	if request.module != "" && (filepath.IsAbs(request.module) || !inside(root, filepath.Join(root, request.module))) {
		return "", overlayKey{}, fmt.Errorf("module %s isn't a directory of the repository", request.module)
	}
	overlayPath, keyed := "", []string{}
	for index := 0; index < len(request.arguments); index++ {
		switch argument := request.arguments[index]; {
		case argument == "-overlay" && index+1 < len(request.arguments):
			overlayPath = request.arguments[index+1]
			index++
		case strings.HasPrefix(argument, "-overlay="):
			overlayPath = strings.TrimPrefix(argument, "-overlay=")
		case argument == "-overlay":
			return "", overlayKey{}, errors.New("-overlay names no file")
		default:
			keyed = append(keyed, argument)
		}
	}
	overlay, overlayInputsError := overlayInputs(root, overlayPath)
	if overlayInputsError != nil {
		return "", overlayKey{}, overlayInputsError
	}
	overlay.path, overlay.arguments = overlayPath, keyed
	parts := []string{
		"go " + request.verb,
		"module " + request.module,
		"package " + portable(root, request.packagePath),
		"output " + request.output,
	}
	for _, argument := range keyed {
		parts = append(parts, "argument "+portable(root, argument))
	}
	parts = append(parts, overlay.flags...)
	parts = append(parts, request.mutationKeys()...)
	for _, setting := range request.environment {
		parts = append(parts, "environment "+portable(root, setting))
	}
	return strings.Join(parts, "\n"), overlay, nil
}

// keyInputs computes the request's key with go list and go env, run where the build runs.
func (request goRequest) keyInputs(root string, overlay overlayKey) (Inputs, error) {
	directory := filepath.Join(root, request.module)
	run := func(arguments ...string) ([]byte, error) {
		command := toolchain.Command("go", arguments...)
		command.Dir = directory
		command.Env = toolchain.Environment(request.environment...)
		output, outputError := command.Output()
		if outputError != nil {
			var exit *exec.ExitError
			if errors.As(outputError, &exit) {
				return nil, fmt.Errorf("go %s: %w\n%s", strings.Join(arguments, " "), outputError, exit.Stderr)
			}
			return nil, outputError
		}
		return output, nil
	}
	listed := listArguments(request.arguments)
	if overlay.path != "" {
		listed = append(listed, "-overlay="+overlay.path)
	}
	asked := []string{"list", "-deps", "-json"}
	if request.verb != "build" {
		// The test variant of each package, so its _test.go files are keyed too: every verb but build reads them (a
		// test binary, GoExports' and GoDirectExports' listings of test variants), and a new verb starts keyed
		// complete, never narrow, until it's shown to read no test (Node's should on #mtvmz1w: "list -export direct"
		// began without it).
		asked = append(asked, "-test")
	}
	listing, runError := run(append(append(asked, listed...), strings.Fields(request.packagePath)...)...)
	if runError != nil {
		return Inputs{}, runError
	}
	// go reports paths as the system resolves them, and the repository's root may be spelled through a symbolic link
	// (macOS's /var is /private/var): a path under either spelling is the repository's, respelled under root, so no
	// file of the tree drops out of the key unseen.
	real := resolved(root)
	respell := func(path string) string {
		if real != "" && real != root && inside(real, path) {
			return filepath.Join(root, mustRelative(real, path))
		}
		return path
	}
	files := map[string]bool{}
	// Each package that reads headers outside its own directory, with those include directories (outsideHeaders).
	outside := map[string][]string{}
	add := func(directory string, names []string) error {
		for _, name := range names {
			// go list -test names some files absolutely, in go's own cache (a test variant's generated sources): not
			// the repository's, so not keyed.
			path := name
			if !filepath.IsAbs(path) {
				path = filepath.Join(directory, name)
			}
			path = respell(path)
			if !inside(root, path) {
				continue
			}
			relative, relativePathError := filepath.Rel(root, path)
			if relativePathError != nil {
				return relativePathError
			}
			relative = filepath.ToSlash(relative)
			// A path the overlay replaces or adds is keyed by the overlay's map and the replacement's content; one the
			// overlay adds isn't on disk to be hashed at all.
			if !slices.Contains(overlay.originals, relative) {
				files[relative] = true
			}
		}
		return nil
	}
	// Each module the listing names, once, in its order, main ones included, and the tree's directories holding a
	// listed package's go.mod: the build's modules, keyed by their entries or, as a fallback, by these go.mod and
	// go.sum files whole (goModuleKeying).
	var closure []module_graph.Module
	var moduleDirectories []string
	decoder := json.NewDecoder(strings.NewReader(string(listing)))
	for {
		var listed struct {
			Directory         string `json:"Dir"`
			Standard, DepOnly bool
			Module            *struct {
				module_graph.Module
				GoMod string
			}
			GoFiles, CgoFiles, CFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
			IgnoredGoFiles, IgnoredOtherFiles                                []string
			// go list spells these keys with their initialisms in capitals.
			CxxFiles    []string `json:"CXXFiles"`
			CgoCflags   []string `json:"CgoCFLAGS"`
			CgoCppflags []string `json:"CgoCPPFLAGS"`
			CgoCxxflags []string `json:"CgoCXXFLAGS"`
		}
		if decodeError := decoder.Decode(&listed); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			return Inputs{}, decodeError
		}
		listed.Directory = respell(listed.Directory)
		// A package outside the tree is in a module of the closure too, which its entry keys.
		if listed.Module != nil {
			if !slices.ContainsFunc(
				closure,
				func(each module_graph.Module) bool { return each.Path == listed.Module.Path },
			) {
				closure = append(closure, listed.Module.Module)
			}
			if inside(root, respell(listed.Module.GoMod)) {
				moduleDirectories = append(moduleDirectories, filepath.Dir(respell(listed.Module.GoMod)))
			}
		}
		if listed.Standard || !inside(root, listed.Directory) {
			continue
		}
		// A file a build constraint leaves out is keyed too, since editing the constraint compiles it in without moving
		// any file the build lists (#kp7mx3z, Cohere's go_listing survey #e4zqn5e). An ignored _test.go counts only in
		// a package a test verb names (recipeEntries' under): go list -test marks it, its test variants and its test
		// main DepOnly false, and its binary is the one that could compile it. Asked of the import path instead ("p
		// [p.test]", p_test), it fell out of a named package go lists no variant of, one whose test files a constraint
		// leaves all out or whose only compiled tests are external, and a constraint edit there kept the old test
		// binary's key.
		ignored := listed.IgnoredGoFiles
		if request.verb == "build" || listed.DepOnly {
			ignored = slices.DeleteFunc(
				slices.Clone(ignored),
				func(file string) bool { return strings.HasSuffix(file, "_test.go") },
			)
		}
		// So is a C, C++, assembly or header file a constraint leaves out (IgnoredOtherFiles), which an edit compiles
		// into a cgo or assembly package (#ntrv3zb). It has no test variant to wait for: no build compiles a
		// dependency's test files, and these aren't test files.
		for _, names := range [][]string{
			listed.GoFiles,
			listed.CgoFiles,
			listed.CFiles,
			listed.CxxFiles,
			listed.HFiles,
			listed.SFiles,
			listed.SysoFiles,
			listed.EmbedFiles,
			ignored,
			listed.IgnoredOtherFiles,
		} {
			if addError := add(listed.Directory, names); addError != nil {
				return Inputs{}, addError
			}
		}
		// A header reached through `#cgo CFLAGS: -I<dir>` is an input too: every file of a directory inside the
		// repository.
		for _, flags := range [][]string{listed.CgoCflags, listed.CgoCppflags, listed.CgoCxxflags} {
			for index, flag := range flags {
				include := strings.TrimPrefix(flag, "-I")
				if flag == "-I" && index+1 < len(flags) {
					include = flags[index+1]
				} else if include == flag {
					continue
				}
				if !filepath.IsAbs(include) {
					include = filepath.Join(listed.Directory, include)
				}
				include = respell(include)
				if inside(root, include) {
					if addError := add(root, []string{mustRelative(root, include)}); addError != nil {
						return Inputs{}, addError
					}
					if filepath.Clean(include) != filepath.Clean(listed.Directory) {
						packagePath := filepath.ToSlash(mustRelative(root, listed.Directory))
						if relative := filepath.ToSlash(
							mustRelative(root, include),
						); !slices.Contains(outside[packagePath], relative) {
							outside[packagePath] = append(outside[packagePath], relative)
						}
					}
				}
			}
		}
	}
	for _, place := range []string{root, directory} {
		if addError := add(place, existing(place, "go.work")); addError != nil {
			return Inputs{}, addError
		}
	}
	// The go env values a build reads beyond its sources (toolchain.GoSettings, each of which toolchain.Environment
	// passes), asked of go under the environment the build gets, so a default counts like a setting, keyed as goSetting
	// says: `GOFLAGS` without its -p share (portable), the workspace by content, the release `GOTOOLCHAIN` selects.
	settings, values, goSettingsError := goSettings(
		directory,
		toolchain.Environment(request.environment...),
		toolchain.GoSettings,
	)
	if goSettingsError != nil {
		return Inputs{}, goSettingsError
	}
	name := "go build " + request.packagePath + " " + request.output
	if request.verb != "build" || request.module != "" {
		name = "go " + request.verb + " " + request.module + " " + request.packagePath + " " + request.output
	}
	modules, whole := goModuleKeying(root, request.module, request.arguments, values, closure)
	if modules == nil {
		sayKeyedWhole(name, whole)
		// A module the build's module or the workspace replaces with a directory of the tree selects versions through
		// its go.mod whether or not the build compiles a package of it (the libraries/cohere/libraries/typescript_shim
		// modules, #c2chyab).
		replaced, localReplacementsError := localReplacements(root, root, directory)
		if localReplacementsError != nil {
			return Inputs{}, localReplacementsError
		}
		for _, module := range append(moduleDirectories, replaced...) {
			if addError := add(module, existing(module, "go.mod", "go.sum")); addError != nil {
				return Inputs{}, addError
			}
		}
	}
	for _, target := range overlay.files {
		files[target] = true
	}
	// A mutation plants into a file the build reads, as a package's source or an overlay's replacement, with a Before
	// that occurs once: anything else would build the unmutated product under a mutant's key.
	for _, mutation := range request.mutations {
		if !files[mutation.File] {
			return Inputs{}, fmt.Errorf(
				"mutation of %s: the build doesn't read it (a package's source the overlay doesn't replace, or an overlay's replacement)",
				mutation.File,
			)
		}
	}
	if _, mutatedError := request.mutated(root); mutatedError != nil {
		return Inputs{}, mutatedError
	}
	inputs := Inputs{Name: name, Flags: append(
		append([]string{"arguments " + strings.Join(overlay.arguments, " ")}, overlay.flags...),
		request.mutationKeys()...,
	), Toolchain: []string{Tool("go", "version")}, Modules: modules}
	for _, packagePath := range slices.Sorted(maps.Keys(outside)) {
		includes := slices.Sorted(slices.Values(outside[packagePath]))
		encoded, encodeError := json.Marshal(outsideHeaderPackage{Package: packagePath, Includes: includes})
		if encodeError != nil {
			return Inputs{}, encodeError
		}
		inputs.Flags = append(inputs.Flags, outsideHeaders+string(encoded))
	}
	inputs.Flags = append(inputs.Flags, settings...)
	// cgo's compiler is read as go runs it, by every word of CC: Environment's default names the build's triple
	// (toolchain.Compilers, toolchain.Triple of toolchain.Platform of the build's environment), and clang picks its
	// config files by target, so its report is the build's triple's (Node's must on #5xsd2ha). A caller's own CC is
	// read as they spelled it, the compiler cgo runs.
	if compiler := strings.Fields(values["CC"]); len(compiler) > 0 {
		inputs.Toolchain = append(inputs.Toolchain, Tool(compiler[0], append(compiler[1:], "--version")...))
	}
	for name := range files {
		inputs.Files = append(inputs.Files, name)
	}
	sort.Strings(inputs.Files)
	return inputs, nil
}
