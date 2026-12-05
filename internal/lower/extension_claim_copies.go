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
//   - every import the copy makes is one the original makes, each judged by the file it resolves to: a relative or
//     absolute specifier is resolved to a path, the copy's against the copy's own directory and then carried onto the
//     original's tree, so a copy can't add an import its original never had, nor name another file that shares a base
//     name with one the original imports, and pass it under the original's line.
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
// it makes is one the original makes, by the file it resolves to. A root that gives it no such original doesn't end the
// search, since a file under the port's directory can also be named as the copy of one file kept elsewhere.
//
// The original is read from the disk while lowering, and it is not one of the program's inputs, so a build key does not
// move when the original changes. That holds today because only a test names a copy (load.Program.CopiedFrom, which
// internal/extensionclaimguard keeps to test files); a caller that is not a test would need the original among the
// program's inputs first.
func (l *lowering) copyOfListed(module *ast.SourceFile, lines map[string]string) bool {
	name := filepath.ToSlash(l.program.FileName(module))
	for _, copied := range l.program.Copies() {
		// A root names a directory, whose files are copies of the files at the same paths under the original, or one
		// file, a copy of the file the original names.
		root := strings.TrimSuffix(filepath.ToSlash(copied.Root), "/")
		var original string
		switch {
		case name == root:
			original = path.Clean(filepath.ToSlash(copied.Original))
		case strings.HasPrefix(name, root+"/"):
			original = path.Join(path.Clean(filepath.ToSlash(copied.Original)), strings.TrimPrefix(name, root+"/"))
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
		copyKeys := importKeys(module, path.Dir(name), l.carriedThroughCopies)
		originalKeys := importKeys(parseClaimSource(original, text), path.Dir(original), func(resolved string) string {
			return resolved
		})
		if importKeysSubset(copyKeys, originalKeys) {
			return true
		}
	}
	return false
}

// carriedThroughCopies moves a path the copy resolves onto the original's tree: a path under a root the program was
// told holds copies becomes the same path under that root's original, the most specific root first, so a file named
// as the copy of another is carried to that other file even inside a directory of copies. A path under no root stays as
// it is, which is how an import respelled as an absolute path into the original's tree still names the original's file.
// A copy placed at another path than its original, as stage1/cohere/lint writes testdata/serialization/rule.a into a
// port's rules, imports the same relative text, and that text resolves in the copy's tree to the file the original's
// resolves to in its own.
func (l *lowering) carriedThroughCopies(resolved string) string {
	var base, replacement string
	for _, copied := range l.program.Copies() {
		root := strings.TrimSuffix(filepath.ToSlash(copied.Root), "/")
		if (resolved == root || strings.HasPrefix(resolved, root+"/")) && len(root) > len(base) {
			base, replacement = root, path.Clean(filepath.ToSlash(copied.Original))
		}
	}
	if base == "" {
		return resolved
	}
	return replacement + strings.TrimPrefix(resolved, base)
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
// name, and a file, a relative path or the absolute one a copy's respelling gives it, by the path it resolves to. A
// relative specifier resolves against directory, and remap carries the resolved path onto the tree it is compared in,
// so a copy's in-package import and its original's name the same path, while a copy that names another file, even one
// with the same base name, or a module the original doesn't, names a key the original lacks.
func importKeys(file *ast.SourceFile, directory string, remap func(resolved string) string) map[string]bool {
	keys := map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if specifier := importSpecifier(node); specifier != nil {
			keys[importKey(specifier.Text(), directory, remap)] = true
		}
		return node.ForEachChild(visit)
	}
	file.AsNode().ForEachChild(visit)
	return keys
}

// importKey is what one specifier names for importKeys.
func importKey(specifier, directory string, remap func(resolved string) string) string {
	switch {
	case strings.HasPrefix(specifier, "/"):
		return "file:" + remap(path.Clean(specifier))
	case specifier == "." || specifier == ".." || strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../"):
		return "file:" + remap(path.Join(directory, specifier))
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
