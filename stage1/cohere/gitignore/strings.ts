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
// and Unicode's other White_Space characters. JavaScript's trim takes `U+FEFF` and not U+0085, so the set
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
        case '\u00a0':
        case '\u1680':
        case '\u2028':
        case '\u2029':
        case '\u202f':
        case '\u205f':
        case '\u3000':
            return true;
    }
    return character >= '\u2000' && character <= '\u200a';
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

// compareCodePoints is strings.Compare: it orders two strings as Go does, by their UTF-8 bytes, which is
// their code points' order. JavaScript's < compares UTF-16 units, and a supplementary character's high
// surrogate (U+D800 to U+DBFF) sorts before U+E000 to U+FFFF there, after them in UTF-8.
export function compareCodePoints(left: string, right: string): number {
    let leftIndex = 0;
    let rightIndex = 0;
    while(leftIndex < left.length && rightIndex < right.length) {
        const leftPoint = left.codePointAt(leftIndex) ?? 0;
        const rightPoint = right.codePointAt(rightIndex) ?? 0;
        if(leftPoint !== rightPoint) {
            return leftPoint < rightPoint ? -1 : 1;
        }
        leftIndex += leftPoint > 0xffff ? 2 : 1;
        rightIndex += rightPoint > 0xffff ? 2 : 1;
    }
    const leftDone = leftIndex >= left.length;
    const rightDone = rightIndex >= right.length;
    if(leftDone && rightDone) {
        return 0;
    }
    return leftDone ? -1 : 1;
}

/*
 * strings.EqualFold for a word of lowercase ASCII letters: whether text is that word under Unicode's simple
 * case folding. Beside each letter's capital, two characters outside ASCII fold to an ASCII letter, the long
 * s (U+017F) to s and the Kelvin sign (U+212A) to k, and Go's EqualFold takes them as those letters.
 */
export function equalFold(text: string, lowercaseWord: string): boolean {
    let wordIndex = 0;
    for(const character of text) {
        const letter = lowercaseWord[wordIndex] ?? '';
        wordIndex++;
        const capital = character >= 'A' && character <= 'Z' && character.toLowerCase() === letter;
        if(
            character !== letter &&
            !capital &&
            !(character === '\u017f' && letter === 's') &&
            !(character === '\u212a' && letter === 'k')
        ) {
            return false;
        }
    }
    return wordIndex === lowercaseWord.length;
}

/*
 * decodeUtf8 is the text a string(bytes) conversion holds, for bytes that are UTF-8. Each sequence that
 * isn't, as many bytes of it as could begin one, reads as U+FFFD, as the WHATWG decoder reads it, where Go
 * keeps the bytes: no path the matcher is asked about holds one, so neither text matches one.
 */
export function decodeUtf8(bytes: readonly number[]): string {
    const points: number[] = [];
    let index = 0;
    while(index < bytes.length) {
        const first = bytes[index] ?? 0;
        index++;
        if(first < 0x80) {
            points.push(first);
            continue;
        }
        // needed is how many continuation bytes the first byte asks for, and lower and upper bound the next
        // one, which rule out an overlong form, a surrogate and a point past U+10FFFF.
        let needed: number;
        let point: number;
        let lower = 0x80;
        let upper = 0xbf;
        if(first >= 0xc2 && first <= 0xdf) {
            needed = 1;
            point = first & 0x1f;
        }
        else if(first >= 0xe0 && first <= 0xef) {
            needed = 2;
            point = first & 0x0f;
            lower = first === 0xe0 ? 0xa0 : 0x80;
            upper = first === 0xed ? 0x9f : 0xbf;
        }
        else if(first >= 0xf0 && first <= 0xf4) {
            needed = 3;
            point = first & 0x07;
            lower = first === 0xf0 ? 0x90 : 0x80;
            upper = first === 0xf4 ? 0x8f : 0xbf;
        }
        else {
            points.push(0xfffd);
            continue;
        }
        let seen = 0;
        while(seen < needed && index < bytes.length) {
            const following = bytes[index] ?? 0;
            if(following < lower || following > upper) {
                break;
            }
            point = point * 64 + (following & 0x3f);
            lower = 0x80;
            upper = 0xbf;
            seen++;
            index++;
        }
        points.push(seen === needed ? point : 0xfffd);
    }
    // A few thousand code points to a call, so a long path never asks for more arguments than a call takes.
    let text = '';
    for(let start = 0; start < points.length; start += 4096) {
        text += String.fromCodePoint(...points.slice(start, start + 4096));
    }
    return text;
}
