function say(one: { readonly a: number } | null): string {
    return one === null ? 'null' : String(one.a);
}
function back(from: { readonly v: { readonly a: number } | string | null }): { readonly a: number } | null {
    const one = from.v;
    if (typeof one === 'string') return null;
    const two: { readonly a: number } | null = one;
    return two;
}
console.log(say(back({ v: null })) + say(back({ v: { a: 3 } })));
