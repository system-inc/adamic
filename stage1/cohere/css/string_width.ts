// The display width of a string as cohere's document printer measures it.
import { wideStarts, wideEnds, emojiPatternSource, narrowEmojiPatternSource } from './print_width_data.ts';
const emojis = new RegExp(emojiPatternSource, 'gu');
const narrow = new RegExp(narrowEmojiPatternSource, 'u');
export function stringWidth(text: string): number {
    let ascii = true;
    for(let i = 0; i < text.length; i++) {
        const c = text.charCodeAt(i);
        if(c < 0x20 || c > 0x7f) {
            ascii = false;
            break;
        }
    }
    if(ascii) return text.length;
    let mapped = '';
    for(let i = 0; i < text.length; i++) {
        const c = text.charCodeAt(i);
        mapped += String.fromCodePoint(c >= 0xd800 && c <= 0xdfff ? 0x100000 + c - 0xd800 : c);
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
    for(const c of rest) {
        const n = c.codePointAt(0) ?? 0;
        decoded += String.fromCharCode(n >= 0x100000 && n <= 0x1007ff ? n - 0x100000 + 0xd800 : n);
    }
    for(const c of decoded) {
        const n = c.codePointAt(0) ?? 0;
        if(n <= 31 || (n >= 127 && n <= 159) || (n >= 0x300 && n <= 0x36f) || (n >= 0xfe00 && n <= 0xfe0f)) continue;
        let lo = 0;
        let hi = wideEnds.length;
        while(lo < hi) {
            const mid = Math.floor((lo + hi) / 2);
            if((wideEnds[mid] ?? 0) < n) lo = mid + 1;
            else hi = mid;
        }
        width += lo < wideEnds.length && (wideStarts[lo] ?? 0) <= n ? 2 : 1;
    }
    return width;
}
