package javascript

import (
    _ "embed"

    "github.com/system-inc/adamic/internal/ir"
)

//go:embed regexp_wildcard.generated.js
var wildcardRegExpGrammar string

func wildcardRegExpRuntime() string {
    return wildcardRegExpGrammar +
        "function adamicWildcardRegExp(pattern, flags) {\n" +
        "    if ((flags !== '' && flags !== 'i') || !adamicWildcardGrammar(pattern)) panic(" + quote(ir.WildcardRegExpStop) + ");\n" +
        "    return new RegExp(pattern, flags);\n}\n"
}
