package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/load"
)

// What internal/extensionclaimguard reads from lower. The guard walks every .a in the repository, so it's a
// test-only package of its own and that read keys its one unit, never lower's (#w3h2sx6, Keys' shape); it reads
// lower's own list, hash and import reader through these, so the guard and the compiler still agree on all three.

// ExtensionClaimGrandfathered is the grandfather list's text, as extension_claim_grandfathered.txt holds it.
func ExtensionClaimGrandfathered() string {
	return extensionClaimGrandfathered
}

// ClaimTextHash is the sha256 by which the compiler matches a file's text to its list line (claimTextHash).
func ClaimTextHash(text string) string {
	return claimTextHash(text)
}

// SourceBreaksClaim reports whether a .a's source breaks rule 1 in a way its spelling settles with no checker, in
// any form importSpecifier reads, an import("x") type among them: a node: import, which only Node's modules have; a
// bare name the pinned Node declarations declare (load.IsNodeBuiltin), which resolves into them as UsesNodeModules
// gives a program them; a relative import of a .ts, judged by extensionClaimBreak; or a require() of a module by
// name, which tsc never resolves in a TypeScript file, so moduleClaimBreak gives it the node: words whatever it
// names. A package needs the checker to tell what it resolves to, so the compiler judges it and this doesn't.
func SourceBreaksClaim(parsed *ast.SourceFile) bool {
	breaks := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if specifier := importSpecifier(node); specifier != nil {
			switch broken := extensionClaimBreak(true, specifier.Text()); {
			case strings.HasPrefix(specifier.Text(), "node:"):
				breaks = true
			case broken == importTypeScript:
				breaks = true
			case broken == importModule && (load.IsNodeBuiltin(specifier.Text()) || ast.IsRequireCall(node, false)):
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
