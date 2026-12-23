function say(one: { readonly a: number } | null): string {
    return one === null ? 'null' : String(one.a);
}
function back(from: { readonly v: { readonly a: number } | string | null }): { readonly a: number } | null {
    return typeof from.v === 'string' ? null : from.v;
}
console.log(say(back({ v: null })) + say(back({ v: { a: 3 } })));
