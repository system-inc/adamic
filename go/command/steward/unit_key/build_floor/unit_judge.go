package build_floor

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

// A unitJudge is a unit's key as the floor judges against it: the files the key reads and how.
type unitJudge struct {
	floor *Floor
	unit  Unit
	// module is the root module's path and directory the unit's package directory.
	module    string
	directory string
	// closureDirectories are the directories its closure holds files of; compilerDirectories are its declared
	// compilers'.
	closureDirectories  map[string]bool
	compilerDirectories map[string]bool
	// read are the files its key reads by content: its closure's, its declared reads', its compilers' closures'.
	read map[string]bool
	// gitlinks are the submodules its reads hold whole, at their commits.
	gitlinks []string
	// packages are the import paths its closure and its declared compilers' closures hold.
	packages map[string]bool
	// covered memoizes coveredPackage, by directory and test.
	covered map[string]string
	// scripts are the checkout's files the verdict read for a run of go, each named in the verdict's Read.
	scripts map[string]bool
	// outside are the imports of a module outside the checkout that a package judged beside the closure makes: a build
	// of a package its key reads by a declared read, not by its closure, builds with that module, which the unit's
	// closure may not reach.
	outside []string
}

// judge is why a site keys the unit wide, or "" when the unit's key holds what it builds and runs.
func (judgment *unitJudge) judge(site build_sites.Site) string {
	if site.Unknown != "" {
		return "unread: " + site.Unknown
	}
	switch site.Kind {
	case "Build", "Exports":
		module, why := judgment.moduleDirectory(site.Module)
		if why != "" {
			return why
		}
		for _, target := range site.Targets {
			if why := judgment.target(module, target, site.Test); why != "" {
				return why
			}
		}
		return judgment.programFlags(site)
	case "Owner":
		if !site.Owner.Known {
			return "its owner is " + valueText(site.Owner)
		}
		owner := strings.Fields(site.Owner.Text)
		if len(owner) == 0 {
			return "its owner is empty"
		}
		// The owner's product test sits in its own _test.go, which no consumer's key names unless it declares the
		// owner, so a closure owner isn't enough: its recipe moves and the key doesn't.
		ownerDirectory := strings.TrimPrefix(strings.TrimPrefix(ownerPackage(owner[0]), judgment.module), "/")
		if ownerDirectory == judgment.directory || judgment.compilerDirectories[ownerDirectory] {
			return ""
		}
		return fmt.Sprintf("it reads a product %s builds, which its key doesn't hold", owner[0])
	case "Exec":
		return judgment.exec(site)
	case "Inputs":
		return judgment.inputs(site)
	}
	return "a site of a kind the floor doesn't know: " + site.Kind
}

// inputs is why a product's Inputs.Files keys the unit wide, or "": every path it gives, a file or a directory from
// the checkout's root, has each tracked file at or below it in the key. The product is built from those files, and a
// unit that reads the product reads them through it, so one its key doesn't hold moves the product and not the key.
func (judgment *unitJudge) inputs(site build_sites.Site) string {
	for _, target := range site.Targets {
		named, inside := judgment.checkoutPath(".", strings.TrimSuffix(target.Text, "/"))
		if !inside {
			return fmt.Sprintf("it gives a product the input %q, which isn't a path of the checkout", target.Text)
		}
		if unread := judgment.unreadTracked(named); unread != "" {
			return fmt.Sprintf("it gives a product the input %s, which its key doesn't read", unread)
		}
	}
	return ""
}

// refusedRuling is why a ruled row can't shadow its site in this unit, or "" when it can. A row's why says the unit's
// key holds every package its site's listing reads, and that stays true only while each is in the unit's closure or a
// declared compiler's: a package that leaves both leaves the key, and a pass reused after its files move is stale. So
// a row naming such a package, or naming none at all, stops shadowing, and the unit keys wide.
func (judgment *unitJudge) refusedRuling(row ruledSite) string {
	if row.ListedPackages == nil {
		return "the row doesn't name the packages its listing reads (listedPackages)"
	}
	unheld := []string{}
	for _, listed := range *row.ListedPackages {
		if !judgment.packages[listed] {
			unheld = append(unheld, listed)
		}
	}
	if len(unheld) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"its listing reads %s, which neither the unit's closure nor a declared compiler's holds",
		strings.Join(unheld, ", "),
	)
}

// programFlags judges a build's flags that change what runs or where it builds (-toolexec, -C, -exec) like the program
// they name: the walker leaves an unread one Unknown already.
func (judgment *unitJudge) programFlags(site build_sites.Site) string {
	for _, flag := range site.Flags {
		switch flag.Name {
		case "-toolexec", "-exec":
			if why := judgment.program(flag.Value, nil, build_sites.Value{Known: true}); why != "" {
				return flag.Name + " " + why
			}
		case "-C":
			if !flag.Value.Known {
				return "-C is " + valueText(flag.Value)
			}
		}
	}
	return ""
}

// moduleDirectory is a build's module directory, from the checkout's root ("." for the root), or why it can't be said.
func (judgment *unitJudge) moduleDirectory(value build_sites.Value) (string, string) {
	if !value.Known {
		return "", "its module is " + valueText(value)
	}
	directory := path.Clean(strings.TrimPrefix(value.Text, "./"))
	if value.Text == "" {
		directory = "."
	}
	module, moduleError := judgment.floor.moduleAt(directory)
	if moduleError != nil || module == "" {
		return "", fmt.Sprintf("its module %q holds no go.mod in the checkout", value.Text)
	}
	return directory, ""
}

// target is why a build of target in module keys the unit wide, or "".
func (judgment *unitJudge) target(module string, target build_sites.Value, test bool) string {
	if !target.Known {
		return "it builds " + valueText(target)
	}
	text := strings.TrimSpace(target.Text)
	switch {
	case text == "":
		return "it builds an empty target"
	case strings.Contains(text, "..."):
		return fmt.Sprintf("it builds the pattern %q", text)
	case strings.HasSuffix(text, ".go"):
		return judgment.coveredFile(path.Join(module, text))
	}
	directory, why := judgment.targetDirectory(module, text)
	if why != "" {
		return why
	}
	if directory == "" {
		// The standard library, which the key's toolchain holds.
		return ""
	}
	return judgment.coveredPackage(directory, test)
}

// targetDirectory is a package target's directory from the checkout's root, "" for the standard library, or why it
// can't be said.
func (judgment *unitJudge) targetDirectory(module, text string) (string, string) {
	if text == "." || strings.HasPrefix(text, "./") || strings.HasPrefix(text, "../") {
		directory := path.Clean(path.Join(module, text))
		if directory == ".." || strings.HasPrefix(directory, "../") {
			return "", fmt.Sprintf("it builds %q, outside the checkout", text)
		}
		return directory, ""
	}
	modulePath, moduleError := judgment.floor.moduleAt(module)
	if moduleError != nil {
		return "", moduleError.Error()
	}
	if text == modulePath {
		return module, ""
	}
	if rest, found := strings.CutPrefix(text, modulePath+"/"); found {
		return path.Clean(path.Join(module, rest)), ""
	}
	if first, _, _ := strings.Cut(text, "/"); !strings.Contains(first, ".") {
		return "", ""
	}
	return "", fmt.Sprintf("it builds %q, a package of no module the checkout holds", text)
}

// coveredFile is why the key doesn't hold a Go file a build compiles, or "": the file read, and its imports covered.
func (judgment *unitJudge) coveredFile(file string) string {
	if !judgment.reads(file) {
		return fmt.Sprintf("it builds %s, which its key doesn't read", file)
	}
	return judgment.importsCovered([]string{file}, file)
}

// reads says whether the key reads file: its own, or under a submodule it reads whole.
func (judgment *unitJudge) reads(file string) bool {
	if judgment.read[file] {
		return true
	}
	for _, gitlink := range judgment.gitlinks {
		if strings.HasPrefix(file, gitlink+"/") {
			return true
		}
	}
	return false
}

// coveredPackage is why the key doesn't hold a package directory a build compiles (its _test.go files too with test),
// or "".
func (judgment *unitJudge) coveredPackage(directory string, test bool) string {
	name := directory + "\x00" + strconv.FormatBool(test)
	if why, found := judgment.covered[name]; found {
		return why
	}
	// A cycle reads as covered while it's asked: the package's own answer is what the cycle comes back to.
	judgment.covered[name] = ""
	why := judgment.coveredPackageCold(directory, test)
	judgment.covered[name] = why
	return why
}

func (judgment *unitJudge) coveredPackageCold(directory string, test bool) string {
	switch {
	case directory == judgment.directory, judgment.compilerDirectories[directory]:
		return ""
	case !test && judgment.closureDirectories[directory]:
		return ""
	}
	for _, gitlink := range judgment.gitlinks {
		if directory == gitlink || strings.HasPrefix(directory, gitlink+"/") {
			return ""
		}
	}
	entries, listError := os.ReadDir(filepath.Join(judgment.floor.checkout.Root, filepath.FromSlash(directory)))
	if listError != nil {
		return fmt.Sprintf("it builds %s, which can't be listed: %v", directory, listError)
	}
	files := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || !test && strings.HasSuffix(name, "_test.go") {
			continue
		}
		files = append(files, path.Join(directory, name))
	}
	if len(files) == 0 {
		return fmt.Sprintf("it builds %s, which holds no Go file", directory)
	}
	for _, file := range files {
		if !judgment.reads(file) {
			kind := "a package"
			if test {
				kind = "a package's tests"
			}
			return fmt.Sprintf("it builds %s, %s its key doesn't hold (%s isn't read)", directory, kind, file)
		}
	}
	return judgment.importsCovered(files, directory)
}

// importsCovered is why the key doesn't hold a package a file of files imports, or "": every import of the checkout's
// own modules covered as a build of it, never its tests, would be.
func (judgment *unitJudge) importsCovered(files []string, what string) string {
	for _, file := range files {
		parsed, parseError := parser.ParseFile(
			token.NewFileSet(),
			filepath.Join(judgment.floor.checkout.Root, filepath.FromSlash(file)),
			nil,
			parser.ImportsOnly,
		)
		if parseError != nil {
			return fmt.Sprintf("it builds %s, whose imports can't be read: %v", what, parseError)
		}
		for _, spec := range parsed.Imports {
			imported, unquoteError := strconv.Unquote(spec.Path.Value)
			if unquoteError != nil {
				return fmt.Sprintf("it builds %s, whose import %s can't be read", what, spec.Path.Value)
			}
			directory, why := judgment.importDirectory(path.Dir(file), imported)
			if why != "" {
				return why
			}
			if directory == "" {
				if first, _, _ := strings.Cut(imported, "/"); strings.Contains(first, ".") {
					judgment.outside = append(judgment.outside, imported)
				}
				continue
			}
			if why := judgment.coveredPackage(directory, false); why != "" {
				return fmt.Sprintf("it builds %s, which imports %s: %s", what, imported, why)
			}
		}
	}
	return ""
}

// importDirectory is an import's directory in the checkout, "" when it's outside it (the standard library, a module
// go.sum pins), or why it can't be said.
func (judgment *unitJudge) importDirectory(from, imported string) (string, string) {
	if first, _, _ := strings.Cut(imported, "/"); !strings.Contains(first, ".") {
		return "", ""
	}
	module, modulePath, moduleError := judgment.floor.moduleOf(from)
	if moduleError != nil {
		return "", moduleError.Error()
	}
	for {
		if imported == modulePath {
			return module, ""
		}
		if rest, found := strings.CutPrefix(imported, modulePath+"/"); found {
			return path.Join(module, rest), ""
		}
		if module == "." {
			break
		}
		// A nested module's import of its parent's packages: the workspace's other modules sit above it.
		if module, modulePath, moduleError = judgment.floor.moduleOf(path.Dir(module)); moduleError != nil {
			return "", moduleError.Error()
		}
	}
	return "", ""
}

// flagInKey says whether an -overlay or -modfile value's file sits in the unit's key.
func (judgment *unitJudge) flagInKey(site build_sites.Site, value build_sites.Value) string {
	if !value.Known {
		return valueText(value)
	}
	module := "."
	if site.Module.Known && site.Module.Text != "" {
		module = path.Clean(site.Module.Text)
	}
	file := path.Clean(path.Join(module, value.Text))
	if path.IsAbs(value.Text) {
		return "an absolute path"
	}
	if judgment.reads(file) {
		return "yes"
	}
	return "no"
}

// exec is why an exec site keys the unit wide, or "".
func (judgment *unitJudge) exec(site build_sites.Site) string {
	if site.Go {
		bases, why := judgment.execDirectory(site.Directory)
		if why != "" {
			return why
		}
		targets := site.Targets
		// A go command that builds with no package named builds the one where it runs.
		if len(targets) == 0 && goBuilds[goVerb(site.Arguments)] {
			targets = []build_sites.Value{{Known: true, Text: "."}}
		}
		for _, target := range targets {
			if !target.Known {
				return "go builds " + valueText(target)
			}
			if why := judgment.goTarget(bases, target.Text, site.Test); why != "" {
				return why
			}
		}
		return judgment.programFlags(site)
	}
	return judgment.program(site.Program, site.Arguments, site.Directory)
}

// execDirectory is the directories an exec runs in, as candidates: its Dir when the source says it, else wherever the
// test runs, which a TestMain may move: the unit's own directory, the checkout's root, or a module's.
func (judgment *unitJudge) execDirectory(value build_sites.Value) ([]string, string) {
	switch {
	case value.Known && value.Text != "" && !path.IsAbs(value.Text):
		return []string{path.Clean(path.Join(judgment.directory, value.Text))}, ""
	case value.Known && value.Text == "":
		return []string{judgment.directory, ".", path.Dir(judgment.directory)}, ""
	}
	return nil, "it runs go in " + valueText(value)
}

// goTarget is why go building text, run in one of bases, keys the unit wide, or "": a relative target resolves where it
// exists, and every place it exists must be covered.
func (judgment *unitJudge) goTarget(bases []string, text string, test bool) string {
	// A pattern names every package beneath where it runs, and that's never a path to look up.
	if strings.Contains(text, "...") {
		return fmt.Sprintf("go builds the pattern %q", text)
	}
	relative := text == "." || strings.HasPrefix(text, "./") || strings.HasPrefix(text, "../")
	if strings.HasSuffix(text, ".go") || relative {
		found := false
		for _, base := range bases {
			candidate := path.Clean(path.Join(base, text))
			if candidate == ".." || strings.HasPrefix(candidate, "../") {
				continue
			}
			_, statError := os.Stat(filepath.Join(judgment.floor.checkout.Root, filepath.FromSlash(candidate)))
			if statError != nil {
				continue
			}
			found = true
			var why string
			if strings.HasSuffix(text, ".go") {
				why = judgment.coveredFile(candidate)
			} else {
				why = judgment.coveredPackage(candidate, test)
			}
			if why != "" {
				return why
			}
		}
		if !found {
			return fmt.Sprintf("go builds %q, which is nowhere in the checkout it could run", text)
		}
		return ""
	}
	// An import path resolves in the module go runs in, which may be any of the bases'.
	for _, base := range bases {
		module, _, moduleError := judgment.floor.moduleOf(base)
		if moduleError != nil {
			return moduleError.Error()
		}
		if why := judgment.target(module, build_sites.Value{Known: true, Text: text}, test); why != "" {
			return why
		}
	}
	return ""
}

// program is why running program with arguments keys the unit wide, or "": a built product or the test binary itself is
// the build's own, a script from the tree is read for go, and any other named program is a tool, whose readable
// arguments are judged for the tracked paths they name (toolArguments).
func (judgment *unitJudge) program(
	program build_sites.Value,
	arguments []build_sites.Value,
	working build_sites.Value,
) string {
	switch {
	case program.Built, program.Self:
		return ""
	case !program.Known && !program.Tail:
		return "it runs " + valueText(program)
	}
	name := program.Text
	if program.Known && (name == "go" || strings.HasSuffix(name, "/go")) {
		return "it runs go with arguments the floor can't read"
	}
	if program.Tail || isScriptPath(name) {
		return judgment.script(program, working)
	}
	if !interpreters[name] && !interpreters[path.Base(name)] {
		return judgment.toolArguments(name, arguments, working)
	}
	for position, argument := range arguments {
		if argument.Known && codeFlags[argument.Text] {
			if position+1 >= len(arguments) || !arguments[position+1].Known {
				return fmt.Sprintf("it runs %s %s with code it can't read", name, argument.Text)
			}
			if goInvocation.MatchString(arguments[position+1].Text) {
				return fmt.Sprintf("it runs %s %s with code that runs go", name, argument.Text)
			}
			return ""
		}
		if argument.Known && strings.HasPrefix(argument.Text, "-") {
			continue
		}
		if !argument.Known && !argument.Tail {
			return fmt.Sprintf("it runs %s on %s", name, valueText(argument))
		}
		return judgment.script(argument, working)
	}
	return ""
}

// toolPathPrefixes are the flag prefixes a path follows inside one argument of a tool, longest first.
var toolPathPrefixes = []string{"-isystem", "-iquote", "-include", "-I", "-L", "-o"}

// toolArguments is why a named tool's arguments key the unit wide, or "": an argument the source states whole that
// names a tracked file or directory, by itself, after `=` or after a path flag such as -I, must name only files the key
// reads. It resolves against the exec's directory, or the unit's own when the source names none, which is where its
// test runs. A tool whose directory the floor can't place, or with an argument it can't read (no constant, or a
// constant tail under a base it can't read, or a response file, `@<file>`, whose words it never reads), could be
// handed any path of the tree, so it is unread: the baseline's residue, counted, never covered, a compiler's in its own
// class (compilerSite). A built product or the test binary itself as an argument names no tracked path, and `@` alone
// or `@{...}` is git's name for a revision, no file.
func (judgment *unitJudge) toolArguments(
	name string,
	arguments []build_sites.Value,
	working build_sites.Value,
) string {
	bases := []string{judgment.directory}
	if !working.Known || working.Text != "" {
		known, unreadDirectory := judgment.execDirectory(working)
		if unreadDirectory != "" {
			return fmt.Sprintf("%s runs in %s, which the floor can't place", name, valueText(working))
		}
		bases = known
	}
	unread := ""
	for _, argument := range arguments {
		if !argument.Known {
			if unread == "" && !argument.Built && !argument.Self {
				unread = fmt.Sprintf("%s's argument %s can't be read", name, valueText(argument))
				if argument.Tail {
					unread = fmt.Sprintf("%s's argument %s sits under a base the floor can't read", name,
						valueText(argument))
				}
			}
			continue
		}
		if responseFile(argument.Text) {
			if unread == "" {
				unread = fmt.Sprintf("%s's argument %q names a response file whose words the floor can't read", name,
					argument.Text)
			}
			continue
		}
		candidates := []string{argument.Text}
		if strings.HasPrefix(argument.Text, "-") {
			candidates = nil
			if _, value, found := strings.Cut(argument.Text, "="); found {
				candidates = append(candidates, value)
			}
			for _, prefix := range toolPathPrefixes {
				if rest, found := strings.CutPrefix(argument.Text, prefix); found && rest != "" {
					candidates = append(candidates, rest)
					break
				}
			}
		}
		for _, candidate := range candidates {
			for _, base := range bases {
				named, inCheckout := judgment.checkoutPath(base, candidate)
				if !inCheckout {
					continue
				}
				if outside := judgment.unreadTracked(named); outside != "" {
					return fmt.Sprintf(
						"%s's argument %q names %s, a tracked path its key doesn't hold (%s isn't read)",
						name,
						argument.Text,
						named,
						outside,
					)
				}
			}
		}
	}
	return unread
}

// responseFile says an argument is `@<file>`, which a compiler, a linker or an archiver reads its arguments from.
func responseFile(argument string) bool {
	return strings.HasPrefix(argument, "@") && argument != "@" && !strings.HasPrefix(argument, "@{")
}

// checkoutPath is candidate as a path from the checkout's root, resolved against base when relative, and whether it
// lies in the checkout.
func (judgment *unitJudge) checkoutPath(base string, candidate string) (string, bool) {
	if candidate == "" {
		return "", false
	}
	resolved := path.Clean(path.Join(base, candidate))
	if path.IsAbs(candidate) {
		root := filepath.ToSlash(filepath.Clean(judgment.floor.checkout.Root))
		inside, found := strings.CutPrefix(path.Clean(candidate), root+"/")
		if !found {
			return "", false
		}
		resolved = inside
	}
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return "", false
	}
	return resolved, true
}

// unreadTracked is a tracked file at or below named that the key doesn't read, or "" when it reads every one, or named
// is no tracked path. A submodule the key reads whole holds what lies beneath it. In one it doesn't, a path is read
// only as a file whose content the key holds: the tree tracks nothing there, so a folder's files are ones it can't
// list.
func (judgment *unitJudge) unreadTracked(named string) string {
	for _, gitlink := range judgment.gitlinks {
		if named == gitlink || strings.HasPrefix(named, gitlink+"/") {
			return ""
		}
	}
	tracked := judgment.floor.checkout.Tracked
	for above := path.Dir(named); above != "." && above != "/"; above = path.Dir(above) {
		if _, found := slices.BinarySearch(tracked, above); found {
			if !judgment.reads(named) {
				return named
			}
			return ""
		}
	}
	if _, found := slices.BinarySearch(tracked, named); found {
		if !judgment.reads(named) {
			return named
		}
		return ""
	}
	prefix := named + "/"
	if named == "." {
		prefix = ""
	}
	start, _ := slices.BinarySearch(tracked, prefix)
	for _, file := range tracked[start:] {
		if !strings.HasPrefix(file, prefix) {
			break
		}
		if !judgment.reads(file) {
			return file
		}
	}
	return ""
}

// script is why a script from the tree keys the unit wide, or "": every tracked file it could be is read, and none runs
// go. A path that names no tracked file isn't the tree's (a box's tool, or what the test made), so it's judged as a
// tool. A tracked file that can't be read keys wide.
func (judgment *unitJudge) script(value build_sites.Value, working build_sites.Value) string {
	root := judgment.floor.checkout.Root
	candidates := []string{}
	bases, unreadDirectory := judgment.execDirectory(working)
	if !value.Tail && unreadDirectory == "" {
		for _, base := range bases {
			candidate := path.Clean(path.Join(base, value.Text))
			if candidate == ".." || strings.HasPrefix(candidate, "../") || slices.Contains(candidates, candidate) {
				continue
			}
			if _, statError := os.Stat(filepath.Join(root, filepath.FromSlash(candidate))); statError == nil {
				candidates = append(candidates, candidate)
			}
		}
	}
	// A constant tail under a base it can't read, or a script whose directory it can't read, is every tracked file the
	// path could end.
	if value.Tail || unreadDirectory != "" {
		tail := strings.TrimPrefix(path.Clean(value.Text), "./")
		for _, file := range judgment.floor.checkout.Tracked {
			if file == tail || strings.HasSuffix(file, "/"+tail) {
				candidates = append(candidates, file)
			}
		}
	}
	for _, candidate := range candidates {
		judgment.scripts[candidate] = true
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(candidate)))
		if readError != nil {
			return fmt.Sprintf("it runs the script %s, which can't be read: %v", candidate, readError)
		}
		if goInvocation.Match(content) {
			return fmt.Sprintf("it runs the script %s, which runs go", candidate)
		}
	}
	return ""
}

// unreadName says whether an exec's program is one the floor can't name: no constant, no constant tail, and neither a
// built product nor the test binary itself. Its name could be go, so unknown keys whole; a program the floor does name
// (git, clang, node) can't run go through its arguments, and a shell or an interpreter is read for the code it runs.
func unreadName(program build_sites.Value) bool {
	return !program.Known && !program.Tail && !program.Built && !program.Self
}

// runsGo is why a site's go command or build may build with modules the unit's key doesn't hold by its entries, or "":
// every build the floor can't place or whose package imports a module outside the closure, every go command (why is
// its judgment, "" for a covered one), a go command whose verb isn't one that builds the packages it names (go mod
// verify, go list all, go env), since nothing says which modules those build with: the words after such a verb are
// arguments, never targets to check, a script or an interpreter's code the floor reads running go, and a program whose
// name the floor can't read, which could be go. A program the floor names that isn't go stays in the baseline's residue
// whatever its arguments, as it is for the key's whole-tree widening: its arguments can't make it run go.
func (judgment *unitJudge) runsGo(site build_sites.Site, why string) string {
	switch site.Kind {
	case "Owner", "Inputs":
		return ""
	case "Build", "Exports":
		if why != "" {
			return "it builds " + why
		}
	case "Exec":
		switch {
		case site.Go && why != "":
			return "it runs go: " + why
		case site.Go && !goBuilds[goVerb(site.Arguments)]:
			return "it runs go " + goVerb(site.Arguments) + ", which builds with modules the floor can't name"
		case !site.Go && strings.Contains(why, "runs go"):
			return "it runs a program that runs go: " + why
		case !site.Go && unreadName(site.Program):
			return "it runs a program whose name the floor can't read, which could be go: " + valueText(site.Program)
		}
	default:
		return "a site of a kind the floor doesn't know: " + site.Kind
	}
	return ""
}
