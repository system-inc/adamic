package lower

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/parser"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
)

// No .a in the repository breaks rule 1 of the claim its extension makes (docs/0.1.md, item 8; #8pmeaj0) but the
// ones the grandfather list holds (extension_claim_grandfathered.txt, #w3h2sx6), and the list only shrinks: the test
// fails on a .a outside the list that breaks rule 1, on a listed path that no longer exists or no longer breaks it,
// and on a list whose lines are out of order, repeated, or name a wave its header doesn't.
//
// Each file is parsed with the compiler's own parser and its imports read by importSpecifier, the refusal's own, so
// the guard and the compiler agree on what an import is. It reads the source alone, with no program, so a file that
// doesn't check, or that refuses for another reason, is still judged, and with no checker to resolve a module by
// name as moduleClaimBreak does, it reads what breaks rule 1 off the source (sourceBreaksClaim). node_modules holds
// packages' own files, and cohere is a submodule, another repository's tree. A conformance case that promises a
// refusal imports what a .a can't on purpose, a_imports_node.a and a_imports_ts.a among them, and
// TestEveryCaseKeepsTheSpecsPromise holds it to the refusal's words, so it isn't judged here and isn't listed.
// Mutants (extension_claim.mutants.md): a listed line removed, and this goes red naming that file as outside the
// list; a line added for a .a that breaks nothing, and this goes red naming it as no longer breaking rule 1.
func TestNoAdamicFileImportsNodeOrTypeScript(t *testing.T) {
	t.Parallel()
	listed, problems := readGrandfathered(extensionClaimGrandfathered)
	for _, problem := range problems {
		t.Errorf("extension_claim_grandfathered.txt: %s", problem)
	}
	// Reads: **/*.a
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	breaking := map[string]bool{}
	err = filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" || name == filepath.Join(root, "cohere") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".a") {
			return nil
		}
		source, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if strings.HasPrefix(filepath.ToSlash(relative), "internal/conformance/testdata/") && conformanceRefusedCase(string(source)) {
			return nil
		}
		// The loader serves X.a to the parser as X.a.ts, a TypeScript file (internal/appleimports does the same).
		served := filepath.ToSlash(name) + ".ts"
		parsed := parser.ParseSourceFile(ast.SourceFileParseOptions{FileName: tspath.RootedFilePathFromAbsolute(served), PathKey: tspath.CaseSensitive.PathKey(tspath.RootedPathFromAbsolute(served))}, string(source), core.ScriptKindTS)
		if sourceBreaksClaim(parsed) {
			breaking[filepath.ToSlash(relative)] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var outside, healed, missing []string
	for relative := range breaking {
		if _, held := listed[relative]; !held {
			outside = append(outside, relative)
		}
	}
	for listedPath := range listed {
		switch {
		case breaking[listedPath]:
		case fileExists(filepath.Join(root, filepath.FromSlash(listedPath))):
			healed = append(healed, listedPath)
		default:
			missing = append(missing, listedPath)
		}
	}
	slices.Sort(outside)
	slices.Sort(healed)
	slices.Sort(missing)
	if len(outside) > 0 {
		t.Errorf("%d .a files outside the grandfather list import a node: module or a .ts; rename each `.ts`, or make its imports `.a` files or `adamic:` modules:\n\t%s", len(outside), strings.Join(outside, "\n\t"))
	}
	if len(healed) > 0 {
		t.Errorf("%d listed .a files no longer break rule 1; remove their lines, since the list only shrinks:\n\t%s", len(healed), strings.Join(healed, "\n\t"))
	}
	if len(missing) > 0 {
		t.Errorf("%d listed paths are no longer .a files in the tree; remove their lines:\n\t%s", len(missing), strings.Join(missing, "\n\t"))
	}
}

// sourceBreaksClaim reports whether a .a's source breaks rule 1 in a way its spelling settles with no checker: a node:
// import, which only Node's modules have, in any form; a relative import of a .ts, judged by extensionClaimBreak; or a
// require() of a module by name, which tsc never resolves in a TypeScript file, so moduleClaimBreak gives it the
// node: words whatever it names. A bare Node builtin or a package imported by any other form needs the checker to
// tell, so the compiler judges it and this doesn't.
func sourceBreaksClaim(parsed *ast.SourceFile) bool {
	breaks := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if specifier := importSpecifier(node); specifier != nil {
			switch broken := extensionClaimBreak(true, specifier.Text()); {
			case strings.HasPrefix(specifier.Text(), "node:"):
				breaks = true
			case broken == importTypeScript:
				breaks = true
			case broken == importModule && ast.IsRequireCall(node, false):
				breaks = true
			}
		}
		if breaks {
			return true
		}
		return node.ForEachChild(visit)
	}
	parsed.AsNode().ForEachChild(visit)
	return breaks
}

// grandfatheredWave is a wave's task as the list's header and its lines write it.
var grandfatheredWave = regexp.MustCompile(`#[0-9a-z]{7}`)

// readGrandfathered reads the grandfather list into its paths and each one's wave, and says what in it breaks the
// header's contract: the six waves, named on the header's lines that begin "#   #", and lines of a path, a tab and
// one of those waves, sorted and each path once.
func readGrandfathered(list string) (map[string]string, []string) {
	var problems []string
	waves := map[string]bool{}
	listed := map[string]string{}
	previous := ""
	for number, line := range strings.Split(list, "\n") {
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "#   #"):
			for _, wave := range grandfatheredWave.FindAllString(line, -1) {
				waves[wave] = true
			}
			continue
		case strings.HasPrefix(line, "#"):
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 2 {
			problems = append(problems, "line "+strconv.Itoa(number+1)+" isn't a path, a tab and a wave: "+line)
			continue
		}
		listedPath, wave := fields[0], fields[1]
		if !waves[wave] {
			problems = append(problems, "line "+strconv.Itoa(number+1)+" names "+wave+", which isn't one of the header's waves")
		}
		if _, twice := listed[listedPath]; twice {
			problems = append(problems, "line "+strconv.Itoa(number+1)+" lists "+listedPath+" again")
		} else if listedPath < previous {
			problems = append(problems, "line "+strconv.Itoa(number+1)+" lists "+listedPath+" after "+previous+", out of order")
		}
		listed[listedPath] = wave
		previous = listedPath
	}
	if len(waves) != 6 {
		problems = append(problems, "the header names "+strconv.Itoa(len(waves))+" waves, not the six its contract holds")
	}
	return listed, problems
}

// fileExists reports whether name is a file.
func fileExists(name string) bool {
	info, err := os.Stat(name)
	return err == nil && !info.IsDir()
}

// conformanceRefusedCase reports whether source is a conformance case that promises a refusal: an "Expect: refused"
// line among its leading comments, as internal/conformance's readExpectation reads one.
func conformanceRefusedCase(source string) bool {
	for _, line := range strings.Split(source, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "//") {
			return false
		}
		if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(line, "//")), "Expect: refused ") {
			return true
		}
	}
	return false
}
