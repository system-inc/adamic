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
