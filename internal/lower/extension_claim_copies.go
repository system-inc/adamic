package lower

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/parser"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
)

// A copy of a listed file borrows its original's exemption (#w3h2sx6, Adamic's ruling on stage1/cohere/lint's
// product tests). Those tests build a mutant of a lint rule, or the port with its imports respelled as absolute paths,
// in a scratch directory, so the file they lower has new bytes and the list, which matches a file by its bytes, no
// longer knows it. The harness says so before lowering (load.Program.CopiedFrom: the files under a root are the files
// of an original directory, or one file is a copy of another, which may sit at another path), and a copy is exempt from rule 1 only when both hold:
//   - its original is on the list, by a line naming the original's path and holding the sha256 of the original's own text
//     as the disk has it now, so a file that has left the list, or has changed since, lends nothing;
//   - every import the copy makes is one the original makes, so a copy can't add an import its original never had and
//     pass it under the original's line.
//
// Rule 1 alone is lent: rule 2, the extension every relative import carries, still holds for a copy. A copy that fails
// either condition is judged as any `.a` is.

// grandfatheredLines is each listed file's sha256 by its path from the repository root, read once from the list, as
// grandfatheredClaims reads the hashes.
var grandfatheredLines = sync.OnceValue(func() map[string]string {
	lines := map[string]string{}
	for _, line := range strings.Split(extensionClaimGrandfathered, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if fields := strings.Split(line, "\t"); len(fields) == 3 {
			lines[fields[0]] = fields[1]
		}
	}
	return lines
})

// copyOfListed reports whether module is a copy of a listed file that borrows the file's exemption: under some root the
// program was told holds copies, its original is listed in lines with the hash of the original's text, and every import
// it makes is one the original makes. A root that gives it no such original doesn't end the search, since a file under
// the port's directory can also be named as the copy of one file kept elsewhere.
func (l *lowering) copyOfListed(module *ast.SourceFile, lines map[string]string) bool {
	name := filepath.ToSlash(l.program.FileName(module))
	for _, copied := range l.program.Copies() {
		// A root names a directory, whose files are copies of the files at the same paths under the original, or one
		// file, a copy of the file the original names.
		root := strings.TrimSuffix(filepath.ToSlash(copied.Root), "/")
		var original string
		switch {
		case name == root:
			original = filepath.ToSlash(copied.Original)
		case strings.HasPrefix(name, root+"/"):
			original = filepath.ToSlash(filepath.Join(copied.Original, strings.TrimPrefix(name, root+"/")))
		default:
			continue
		}
		data, err := os.ReadFile(original)
		if err != nil {
			// An original the disk can't give is no listed file.
			continue
		}
		text := string(data)
		if !listedAt(lines, original, claimTextHash(text)) {
			continue
		}
		if importKeysSubset(importKeys(module), importKeys(parseClaimSource(original, text))) {
			return true
		}
	}
	return false
}

// listedAt reports whether lines has a line for a file at original, a path from the repository root named at the end of
// original's absolute path, holding hash.
func listedAt(lines map[string]string, original, hash string) bool {
	for listed, listedHash := range lines {
		if listedHash == hash && strings.HasSuffix(original, "/"+listed) {
			return true
		}
	}
	return false
}

// parseClaimSource parses a file's text as the loader would a `.a`, which tsc reads as TypeScript, with no checker.
func parseClaimSource(name, text string) *ast.SourceFile {
	return parser.ParseSourceFile(ast.SourceFileParseOptions{
		FileName: tspath.RootedFilePathFromAbsolute(name),
		PathKey:  tspath.CaseSensitive.PathKey(tspath.RootedPathFromAbsolute(name)),
	}, text, core.ScriptKindTS)
}

// importKeys are the imports a file makes, in every form importSpecifier reads, each by what it names: a module by its
// name, and a file, a relative path or the absolute one a copy's respelling gives it, by its last segment. A copy's
// respelled path and its original's relative one name the same last segment, and a copy that names another file, or a
// module the original doesn't, names a key the original lacks.
func importKeys(file *ast.SourceFile) map[string]bool {
	keys := map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if specifier := importSpecifier(node); specifier != nil {
			keys[importKey(specifier.Text())] = true
		}
		return node.ForEachChild(visit)
	}
	file.AsNode().ForEachChild(visit)
	return keys
}

// importKey is what one specifier names for importKeys.
func importKey(specifier string) string {
	if specifier == "." || specifier == ".." || strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../") || strings.HasPrefix(specifier, "/") {
		return "file:" + path.Base(specifier)
	}
	return "module:" + specifier
}

// importKeysSubset reports whether every key of copied is a key of original.
func importKeysSubset(copied, original map[string]bool) bool {
	for key := range copied {
		if !original[key] {
			return false
		}
	}
	return true
}
