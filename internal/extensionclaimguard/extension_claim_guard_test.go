// Package extensionclaimguard holds every .a in the repository to rule 1 of the claim its extension makes, but
// the files the grandfather list holds. It is a test-only package of its own, so its read of the whole tree keys
// this one unit and none of internal/lower's products (#w3h2sx6, Keys' shape, as #nm7z8fv's firstlinkphases).
package extensionclaimguard

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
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
	"github.com/system-inc/adamic/internal/lower"
)

// No .a in the repository breaks rule 1 of the claim its extension makes (docs/0.1.md, item 8; #8pmeaj0) but the ones
// the grandfather list holds (internal/lower/extension_claim_grandfathered.txt, #w3h2sx6), and the list only shrinks:
// the test fails on a .a outside the list that breaks rule 1, on a listed path that no longer exists or no longer
// breaks it, on a listed file whose text no longer hashes to its line's sha256, which the compiler keys the exemption
// by, and on a list whose lines are out of order, repeated, or name a wave its header doesn't.
//
// Each file is parsed with the compiler's own parser and its imports read by lower's importSpecifier, the refusal's
// own, so the guard and the compiler agree on what an import is. It reads the source alone, with no program, so a file
// that doesn't check, or that refuses for another reason, is still judged, and with no checker to resolve a module by
// name as moduleClaimBreak does, it reads what breaks rule 1 off the source (lower.SourceBreaksClaim). It matches a
// listed file by lower.ClaimTextHash, the hash the compiler keys the exemption by. node_modules holds packages' own
// files, and cohere is a submodule, another repository's tree. A conformance case that promises a refusal imports what
// a .a can't on purpose, a_imports_node.a and a_imports_ts.a among them, and TestEveryCaseKeepsTheSpecsPromise holds it
// to the refusal's words, so it isn't judged here and isn't listed.
// Mutants (internal/lower/extension_claim.mutants.md): a listed line removed, and this goes red naming that file as
// outside the list; a line added for a .a that breaks nothing, and this goes red naming it as no longer breaking rule
// 1; a line's sha256 changed, and this goes red naming the file's own.
func TestNoAdamicFileImportsNodeOrTypeScript(t *testing.T) {
	t.Parallel()
	listed, problems := readGrandfathered(lower.ExtensionClaimGrandfathered())
	for _, problem := range problems {
		t.Errorf("extension_claim_grandfathered.txt: %s", problem)
	}
	// Reads: *.a
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	breaking := map[string]bool{}
	hashes := map[string]string{}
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
		if lower.SourceBreaksClaim(parsed) {
			breaking[filepath.ToSlash(relative)] = true
		}
		hashes[filepath.ToSlash(relative)] = lower.ClaimTextHash(string(source))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var outside, healed, missing, rehashed []string
	for relative := range breaking {
		if _, held := listed[relative]; !held {
			outside = append(outside, relative)
		}
	}
	for listedPath, hash := range listed {
		switch {
		case breaking[listedPath] && hashes[listedPath] != hash:
			rehashed = append(rehashed, listedPath+": its text's sha256 is "+hashes[listedPath]+", its line says "+hash)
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
	slices.Sort(rehashed)
	if len(outside) > 0 {
		t.Errorf("%d .a files outside the grandfather list import a node: module or a .ts; rename each `.ts`, or make its imports `.a` files, 'adamic' or `adamic:` modules:\n\t%s", len(outside), strings.Join(outside, "\n\t"))
	}
	if len(healed) > 0 {
		t.Errorf("%d listed .a files no longer break rule 1; remove their lines, since the list only shrinks:\n\t%s", len(healed), strings.Join(healed, "\n\t"))
	}
	if len(rehashed) > 0 {
		t.Errorf("%d listed .a files no longer hash to their lines, so the compiler no longer passes over them; a file edited that still breaks rule 1 takes its new sha256 on its line:\n\t%s", len(rehashed), strings.Join(rehashed, "\n\t"))
	}
	if len(missing) > 0 {
		t.Errorf("%d listed paths are no longer .a files in the tree; remove their lines:\n\t%s", len(missing), strings.Join(missing, "\n\t"))
	}
}

// Only a test names a copy (load.Program.CopiedFrom, #w3h2sx6, Adamic's ruling): no Go file under cmd/ or internal/
// that isn't a _test.go file calls it, since a build that said a file was a copy of a listed one would borrow the
// listed file's exemption from the claim. A compiler that lowers a program for a person never names one. The files are
// parsed as Go, and a call of a method of that name counts whatever it is called on. Mutant
// (internal/lower/extension_claim.mutants.md): a non-test file under internal/ that calls it, and this goes red naming
// the file.
func TestOnlyATestNamesACopy(t *testing.T) {
	t.Parallel()
	// Reads: cmd/*.go
	// Reads: internal/*.go
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var callers []string
	for _, top := range []string{"cmd", "internal"} {
		err = filepath.WalkDir(filepath.Join(root, top), func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "node_modules" || entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			parsed, err := goparser.ParseFile(token.NewFileSet(), name, nil, goparser.SkipObjectResolution)
			if err != nil {
				// A Go file that doesn't parse is the build's to say, not this test's.
				return nil
			}
			goast.Inspect(parsed, func(node goast.Node) bool {
				if call, ok := node.(*goast.CallExpr); ok {
					if selector, ok := call.Fun.(*goast.SelectorExpr); ok && selector.Sel.Name == "CopiedFrom" {
						relative, _ := filepath.Rel(root, name)
						callers = append(callers, filepath.ToSlash(relative))
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(callers)
	if len(callers) > 0 {
		t.Errorf("%d non-test Go files call load.Program.CopiedFrom, which only a test may; a build that names a copy borrows a listed file's exemption from the claim:\n\t%s", len(callers), strings.Join(callers, "\n\t"))
	}
}

// grandfatheredWave is a wave's task as the list's header and its lines write it.
var grandfatheredWave = regexp.MustCompile(`#[0-9a-z]{7}`)

// grandfatheredHash is a sha256 as a list line writes it, 64 lowercase hex digits.
var grandfatheredHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// readGrandfathered reads the grandfather list into its paths and each one's sha256, and says what in it breaks the
// header's contract: the six waves, named on the header's lines that begin "#   #", and lines of a path, a sha256 and
// one of those waves, a tab apart, sorted and each path once.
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
		at := "line " + strconv.Itoa(number+1)
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			problems = append(problems, at+" isn't a path, a sha256 and a wave, a tab apart: "+line)
			continue
		}
		listedPath, hash, wave := fields[0], fields[1], fields[2]
		if !grandfatheredHash.MatchString(hash) {
			problems = append(problems, at+" writes "+hash+", which isn't a sha256 in lowercase hex")
		}
		if !waves[wave] {
			problems = append(problems, at+" names "+wave+", which isn't one of the header's waves")
		}
		if _, twice := listed[listedPath]; twice {
			problems = append(problems, at+" lists "+listedPath+" again")
		} else if listedPath < previous {
			problems = append(problems, at+" lists "+listedPath+" after "+previous+", out of order")
		}
		listed[listedPath] = hash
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
