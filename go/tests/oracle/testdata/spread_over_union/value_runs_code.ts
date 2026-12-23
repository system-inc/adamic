type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
const seen: string[] = [];
function value(text: string): string {
    seen.push(text);
    return text + String(seen.length);
}
function put(one: One): string {
    const next = { ...one, v: value(one.kind) };
    return next.kind + next.v;
}
console.log(put({ kind: 'a', v: 4660 }) + put({ kind: 'b', v: 's' }) + seen.join());
