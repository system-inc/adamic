function show(one: { readonly v: string | number }): string {
    return String(one.v);
}
function hand(take: (one: { readonly v: number }) => string): string {
    return take({ v: 1 });
}
console.log(hand(show));
