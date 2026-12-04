/*
 * A port of cohere's internal/typescript_language/ecmascript/directives (directives.go and subject.go) to Adamic 0.1:
 * the grammar of suppression comments, and the short list of rules whose findings are about those
 * comments. Each piece names the Go it reads as.
 *
 * Where the port differs from the Go, and why:
 *
 *   - Go's multiple results are objects or undefined, since stage 0 doesn't lower a tuple as a value
 *     yet (gitignore's `GAPS.md`, gap 8): ParseDisable's (Disable, bool) is a DisableInterface or
 *     undefined, ParseEnable's (rules, found) the rules or undefined, splitScope's three results a
 *     ScopeReadInterface or undefined, and splitReason's two a DirectiveReasonInterface.
 *   - Recognize's (scopeWord, honored) is the scope word, or '' where the comment isn't one. It would
 *     be undefined, but stage 0 writes `return undefined` from a function returning string | undefined
 *     as C that clang refuses (media_query's `GAPS.md`, gap 2). For the same reason, and gap 2 here for an
 *     array, splitDirective returns a DirectiveRestInterface and ParseEnable an EnableInterface,
 *     objects, which may be undefined, where the natural results are a string and a list.
 *   - Go's Scope is an int enum; here it is the union of its names.
 *   - cohere 8e30b756 uses JavaScript whitespace for trimming and directive-word boundaries,
 *     matching ESLint. The same set is spelled out here over UTF-16 units.
 */

// directives.go: the honored spellings. `cohere-disable` is what new code writes; `verify-disable` is
// what this tool's directives were called before the rename to Cohere; `eslint-disable` is the
// spelling the existing corpus uses, permanent, not transitional; `oxlint-disable` is the spelling of
// the gate Cohere replaces.
export const DirectiveCohere = 'cohere-disable';
export const DirectiveVerify = 'verify-disable';
export const DirectiveEslint = 'eslint-disable';
export const DirectiveOxlint = 'oxlint-disable';

// directives.go: disableDirectives, every honored disable spelling.
const disableDirectives: readonly string[] = [DirectiveCohere, DirectiveVerify, DirectiveEslint, DirectiveOxlint];

// directives.go: enableDirectives, which close a block, one per disable spelling.
const enableDirectives: readonly string[] = ['cohere-enable', 'verify-enable', 'eslint-enable', 'oxlint-enable'];

// directives.go: Scope, the span a disable directive covers: the line after the comment, the line the
// comment sits on, or from the comment's own line to a matching enable, or to the end of the file.
export type ScopeType = 'next-line' | 'same-line' | 'file';

// directives.go: Disable, one parsed disable directive. rules empty means blanket; reason '' means
// the author did not say why.
export interface DisableInterface {
    readonly scope: ScopeType;
    readonly rules: readonly string[];
    readonly reason: string;
}

// directives.go: the scope words, in ESLint's vocabulary.
export const ScopeWordDisable = 'eslint-disable';
export const ScopeWordDisableLine = 'eslint-disable-line';
export const ScopeWordDisableNextLine = 'eslint-disable-next-line';
export const ScopeWordEnable = 'eslint-enable';

// isJavaScriptSpace is ECMAScript WhiteSpace and LineTerminator. Every one is a single UTF-16 unit.
function isJavaScriptSpace(unit: number): boolean {
    switch(unit) {
        case 0x09:
        case 0x0a:
        case 0x0b:
        case 0x0c:
        case 0x0d:
        case 0x20:
        case 0xfeff:
        case 0xa0:
        case 0x1680:
        case 0x2028:
        case 0x2029:
        case 0x202f:
        case 0x205f:
        case 0x3000:
            return true;
    }
    return unit >= 0x2000 && unit <= 0x200a;
}

// trimWhitespace is cohere's text.TrimWhitespace, which matches JavaScript's trim.
export function trimWhitespace(text: string): string {
    let start = 0;
    while(start < text.length && isJavaScriptSpace(text.charCodeAt(start))) {
        start++;
    }
    let end = text.length;
    while(end > start && isJavaScriptSpace(text.charCodeAt(end - 1))) {
        end--;
    }
    return text.slice(start, end);
}

// directives.go: isLineComment, whether a comment is the `//` form. A file-scope disable and an enable
// are directives only in a block comment, which is ESLint's grammar.
function isLineComment(commentText: string): boolean {
    return commentText.startsWith('//');
}

// directives.go: stripCommentMarkers removes `//`, `/*`, `*/`, and any `*` continuation markers, so a
// reason that wraps across a block comment's lines parses as one reason.
function stripCommentMarkers(commentText: string): string {
    let text = commentText;

    if(text.startsWith('//')) {
        return text.slice(2);
    }

    // strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
    if(text.startsWith('/*')) {
        text = text.slice(2);
    }
    if(text.endsWith('*/')) {
        text = text.slice(0, text.length - 2);
    }
    if(!text.includes('\n')) {
        return text;
    }

    const lines = text.split('\n');
    for(let index = 0; index < lines.length; index++) {
        const line = trimWhitespace(lines[index] ?? '');
        lines[index] = line.startsWith('*') ? line.slice(1) : line;
    }
    return lines.join(' ');
}

// directives.go: splitDirective's results: what follows an honored directive word.
interface DirectiveRestInterface {
    readonly rest: string;
}

// directives.go: splitDirective finds an honored directive word at the start of the comment body. A
// directive has to be the first thing in its comment to count, or every sentence that mentions one
// becomes a suppression.
function splitDirective(body: string): DirectiveRestInterface | undefined {
    for(const candidate of disableDirectives) {
        if(body.startsWith(candidate)) {
            return { rest: body.slice(candidate.length) };
        }
    }
    return undefined;
}

// directives.go: endsWord, whether the comment ends or JavaScript whitespace follows the word.
function endsWord(rest: string): boolean {
    return rest === '' || isJavaScriptSpace(rest.charCodeAt(0));
}

// directives.go: splitScope's results, the scope and what follows it, when the scope word is whole.
interface ScopeReadInterface {
    readonly scope: ScopeType;
    readonly remainder: string;
}

// directives.go: splitScope reads the scope suffix and returns what follows it. `-next-line` must be
// tested before the bare form, or every next-line directive reads as a file-level disable; the cases
// are written longest first so the ordering is visible.
function splitScope(rest: string): ScopeReadInterface | undefined {
    if(rest.startsWith('-next-line')) {
        const remainder = rest.slice('-next-line'.length);
        return endsWord(remainder) ? { scope: 'next-line', remainder } : undefined;
    }
    if(rest.startsWith('-line')) {
        const remainder = rest.slice('-line'.length);
        return endsWord(remainder) ? { scope: 'same-line', remainder } : undefined;
    }
    if(endsWord(rest)) {
        // The bare, file-level form.
        return { scope: 'file', remainder: rest };
    }
    // The directive is a prefix of a longer word, `eslint-disable-nonsense` or `eslint-disabled`.
    return undefined;
}

// directives.go: splitReason's results, the comment's directive and the reason after its separator.
interface DirectiveReasonInterface {
    readonly directive: string;
    readonly reason: string;
}

/*
 * directives.go: splitReason separates a comment's directive from the ` -- reason` that may follow it,
 * each trimmed; the scan is the Go's reasonSeparator.
 *
 * The separator is ESLint's, `/\s-{2,}\s/u` in ConfigCommentParser: whitespace, two or more dashes,
 * whitespace, and the first match wins. Dashes touching either neighbor are text, so `a--b` is one rule
 * name and `no-debugger --why` names a rule of that whole spelling, each matching nothing, as in ESLint.
 * The search runs on the comment before it is trimmed, because the whitespace that closes the separator
 * may be the comment's last character: a block comment whose text is `eslint-disable foo -- ` has a
 * separator and `// eslint-disable-next-line foo --` does not. Every whitespace character and the dash
 * are one UTF-16 unit, so a scan over units is the Go's scan over runes.
 */
function splitReason(value: string): DirectiveReasonInterface {
    for(let index = 0; index < value.length; index++) {
        if(!isJavaScriptSpace(value.charCodeAt(index))) {
            continue;
        }
        let dashes = index + 1;
        while(dashes < value.length && value.charCodeAt(dashes) === 0x2d) {
            dashes++;
        }
        if(dashes - (index + 1) >= 2 && dashes < value.length && isJavaScriptSpace(value.charCodeAt(dashes))) {
            return {
                directive: trimWhitespace(value.slice(0, index)),
                reason: trimWhitespace(value.slice(dashes + 1)),
            };
        }
    }
    return { directive: trimWhitespace(value), reason: '' };
}

// directives.go: unquoteRuleName removes one pair of matching quotes, `"` or `'`, from around a trimmed name.
// Mismatched quotes, or a quote at one end alone, leave the name as written.
function unquoteRuleName(name: string): string {
    const quote = name.charCodeAt(0);
    if(name.length >= 2 && (quote === 0x22 || quote === 0x27) && name.charCodeAt(name.length - 1) === quote) {
        return name.slice(1, name.length - 1);
    }
    return name;
}

// directives.go: parseRuleNames splits a comma-separated rule list, dropping empties. Each name is trimmed and
// then loses one pair of matching quotes, ESLint's parseListConfig, so `"no-debugger"` names `no-debugger`. The
// Go returns nil for an empty list; the port, an empty one.
function parseRuleNames(list: string): readonly string[] {
    const names: string[] = [];
    if(list === '') {
        return names;
    }
    for(const part of list.split(',')) {
        const name = unquoteRuleName(trimWhitespace(part));
        if(name !== '') {
            names.push(name);
        }
    }
    return names;
}

/*
 * directives.go: ParseDisable reads one comment's full source text, delimiters included, as a disable
 * directive:
 *
 * 	<tool>-disable[-next-line|-line] [rule[, rule...]] [-- reason]
 *
 * Everything after the directive word is optional. No rules means blanket. No reason means the author
 * did not say why, which is recorded rather than rejected.
 */
export function parseDisable(commentText: string): DisableInterface | undefined {
    const split = splitReason(stripCommentMarkers(commentText));

    const directive = splitDirective(split.directive);
    if(directive === undefined) {
        return undefined;
    }

    const scopeRead = splitScope(directive.rest);
    if(scopeRead === undefined) {
        return undefined;
    }
    if(scopeRead.scope === 'file' && isLineComment(commentText)) {
        return undefined;
    }

    return { scope: scopeRead.scope, rules: parseRuleNames(trimWhitespace(scopeRead.remainder)), reason: split.reason };
}

// directives.go: ParseEnable's results: the rule names an enable closes. No names closes every open
// block.
export interface EnableInterface {
    readonly rules: readonly string[];
}

// directives.go: ParseEnable reads one comment's full source text as an enable directive, or gives
// undefined for a comment that isn't one.
export function parseEnable(commentText: string): EnableInterface | undefined {
    if(isLineComment(commentText)) {
        return undefined;
    }
    const body = splitReason(stripCommentMarkers(commentText)).directive;

    for(const directive of enableDirectives) {
        if(!body.startsWith(directive)) {
            continue;
        }
        const rest = body.slice(directive.length);
        // Same anchoring rule as a disable: the directive has to be the whole word.
        if(!endsWord(rest)) {
            continue;
        }
        return { rules: parseRuleNames(trimWhitespace(rest)) };
    }
    return undefined;
}

// directives.go: Recognize reports which directive a comment is, as its scope word, or '' when it is
// none the suppression index acts on.
export function recognize(commentText: string): string {
    const parsed = parseDisable(commentText);
    if(parsed !== undefined) {
        switch(parsed.scope) {
            case 'next-line':
                return ScopeWordDisableNextLine;
            case 'same-line':
                return ScopeWordDisableLine;
            case 'file':
                return ScopeWordDisable;
        }
    }
    if(parseEnable(commentText) !== undefined) {
        return ScopeWordEnable;
    }
    return '';
}

// subject.go: subjectRules, the rules whose findings are about a directive comment itself. The Go
// writes it only from init, before the first file is walked; the driver registers them before it
// builds an index, the same way.
const subjectRules = new Map<string, boolean>();

// subject.go: RegisterSubject declares that a rule reports on suppression comments themselves, so the
// suppression index must not let a directive silence the finding about itself.
export function registerSubject(ruleName: string): void {
    subjectRules.set(ruleName, true);
}

// subject.go: IsSubject is whether a rule registered itself through RegisterSubject.
export function isSubject(ruleName: string): boolean {
    return subjectRules.get(ruleName) === true;
}
