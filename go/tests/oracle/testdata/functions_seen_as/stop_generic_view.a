function show(one: { readonly v: string | number }): string {
    return String(one.v);
}
const seen: <T extends { readonly v: string | number }>(from: T) => string = show;
const held: { readonly v: number } = { v: 1 };
console.log(seen<{ readonly v: number }>(held));
