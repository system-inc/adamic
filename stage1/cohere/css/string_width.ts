// The display width of a string as cohere's document printer measures it.
import { wideStarts, wideEnds, emojiPatternSource, narrowEmojiPatternSource } from './print_width_data.ts';
const emojis = new RegExp(emojiPatternSource, 'gu');
const narrow = new RegExp(narrowEmojiPatternSource, 'u');
export function stringWidth(text: string): number {
    let ascii = true;
    for(let unit = 0; unit < text.length; unit++) {
        const code = text.charCodeAt(unit);
        if(code < 0x20 || code > 0x7f) {
            ascii = false;
            break;
        }
    }
    if(ascii) return text.length;
    let mapped = '';
    for(let unit = 0; unit < text.length; unit++) {
        const code = text.charCodeAt(unit);
        mapped += String.fromCodePoint(code >= 0xd800 && code <= 0xdfff ? 0x100000 + code - 0xd800 : code);
    }
    let width = 0;
    let rest = '';
    let start = 0;
    emojis.lastIndex = 0;
    let match = emojis.exec(mapped);
    while(match !== null) {
        const emoji = match[0] ?? '';
        width += narrow.test(emoji) ? 1 : 2;
        rest += mapped.slice(start, match.index);
        start = match.index + emoji.length;
        match = emojis.exec(mapped);
    }
    rest += mapped.slice(start);
    let decoded = '';
    for(const character of rest) {
        const point = character.codePointAt(0) ?? 0;
        decoded += String.fromCharCode(point >= 0x100000 && point <= 0x1007ff ? point - 0x100000 + 0xd800 : point);
    }
    for(const character of decoded) {
        const point = character.codePointAt(0) ?? 0;
        if(
            point <= 31 ||
            (point >= 127 && point <= 159) ||
            (point >= 0x300 && point <= 0x36f) ||
            (point >= 0xfe00 && point <= 0xfe0f)
        )
            continue;
        let lo = 0;
        let hi = wideEnds.length;
        while(lo < hi) {
            const mid = Math.floor((lo + hi) / 2);
            if((wideEnds[mid] ?? 0) < point) lo = mid + 1;
            else hi = mid;
        }
        width += lo < wideEnds.length && (wideStarts[lo] ?? 0) <= point ? 2 : 1;
    }
    return width;
}
