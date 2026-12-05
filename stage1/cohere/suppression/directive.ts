/*
 * A port of cohere's internal/lint/suppression/suppression.go's Directive to Adamic 0.1: one suppression
 * comment, resolved to the lines and rules it covers, and how it matches a rule's name. suppression.ts
 * builds them and asks them.
 *
 * Go's Kind is an int enum with a String method; here it is the union of those strings.
 */

// suppression.go: Kind, the scope a directive covers. 'next-line' silences the line after the comment
// (372 of 387 directives in cohere's corpus, so the form to get exactly right), 'same-line' the line
// the comment sits on, and 'file' from the comment's own line to a matching enable, or to the end of
// the file.
export type KindType = 'next-line' | 'same-line' | 'file';

// suppression.go: matchesRuleName resolves a comment's rule name against a registry rule name: exact
// first, then plugin-qualified. The suffix has to fall on a `/` boundary, or `no-enum` would match
// `consistency-no-enum` and a directive would silence rules its author never named.
function matchesRuleName(named: string, ruleName: string): boolean {
    if(named === ruleName) {
        return true;
    }
    // strings.TrimSuffix(named, ruleName), and whether it trimmed anything.
    if(named.endsWith(ruleName) && ruleName !== '') {
        const prefix = named.slice(0, named.length - ruleName.length);
        return prefix.endsWith('/');
    }
    return false;
}

// suppression.go: Directive, one suppression comment, resolved to the lines and rules it covers.
export class Directive {
    readonly kind: KindType;

    // The rule names the comment named. Empty means it named none, which silences everything in its
    // scope: a blanket.
    readonly rules: readonly string[];

    // The text after ` -- `, trimmed. '' means the author did not say why.
    readonly reason: string;

    // The zero-based line the comment starts on.
    line = 0;

    // The inclusive zero-based line span this directive covers.
    startLine = 0;
    endLine = 0;

    // The comment's own range, so an unused directive can be reported where it sits.
    pos = 0;
    end = 0;

    // The findings this directive actually withheld.
    applied = 0;

    constructor(kind: KindType, rules: readonly string[], reason: string) {
        this.kind = kind;
        this.rules = rules;
        this.reason = reason;
    }

    // suppression.go: HasReason is whether the author said why.
    hasReason(): boolean {
        return this.reason !== '';
    }

    // suppression.go: Covers is whether this directive applies to ruleName on a zero-based line. One
    // naming no rules covers every rule; one naming rules covers only those, matched by plugin-qualified
    // suffix.
    covers(ruleName: string, line: number): boolean {
        if(line < this.startLine || line > this.endLine) {
            return false;
        }
        if(this.rules.length === 0) {
            return true;
        }
        for(const named of this.rules) {
            if(matchesRuleName(named, ruleName)) {
                return true;
            }
        }
        return false;
    }
}
