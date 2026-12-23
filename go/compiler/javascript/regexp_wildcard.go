package javascript

import "github.com/system-inc/adamic/go/compiler/ir"

// wildcardRegExpRuntime is what a program with a wildcard constructor carries: the recognizer, then the check.
func wildcardRegExpRuntime() string {
	return wildcardRegExpGrammar +
		"function adamicWildcardRegExp(pattern, flags) {\n" +
		"    if ((flags !== '' && flags !== 'i') || !adamicWildcardGrammar(pattern)) panic(" +
		quote(ir.WildcardRegExpStop) + ");\n" +
		"    return new RegExp(pattern, flags);\n}\n"
}
