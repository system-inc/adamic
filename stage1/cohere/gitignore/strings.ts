/*
 * The Go strings functions cohere's internal/gitignore/gitignore.go calls, for its port to Adamic 0.1.
 */

// strings.CutPrefix: text without the prefix, and whether it had it.
export function cutPrefix(text: string, prefix: string): readonly [string, boolean] {
    if(text.startsWith(prefix)) {
        return [text.slice(prefix.length), true];
    }
    return [text, false];
}

// strings.TrimPrefix.
export function trimPrefix(text: string, prefix: string): string {
    return text.startsWith(prefix) ? text.slice(prefix.length) : text;
}

// strings.TrimSuffix.
export function trimSuffix(text: string, suffix: string): string {
    return suffix !== '' && text.endsWith(suffix) ? text.slice(0, text.length - suffix.length) : text;
}

// isSpace is unicode.IsSpace: the Latin-1 spaces, `\t`, `\n`, `\v`, `\f`, `\r`, ` `, U+0085 and U+00A0,
// and Unicode's other White_Space characters. JavaScript's trim takes U+FEFF and not U+0085, so the set
// is written out.
function isSpace(character: string): boolean {
    switch(character) {
        case '\t':
        case '\n':
        case '\v':
        case '\f':
        case '\r':
        case ' ':
        case '\u0085':
        case ' ':
        case ' ':
        case ' ':
        case ' ':
        case ' ':
        case ' ':
        case '　':
            return true;
    }
    return character >= ' ' && character <= ' ';
}

// strings.TrimSpace: text without the spaces (isSpace) at either end.
export function trimSpace(text: string): string {
    let start = 0;
    while(start < text.length && isSpace(text[start] ?? '')) {
        start++;
    }
    let end = text.length;
    while(end > start && isSpace(text[end - 1] ?? '')) {
        end--;
    }
    return text.slice(start, end);
}
