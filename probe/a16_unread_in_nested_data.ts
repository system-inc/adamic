interface Outer<T> {
    readonly inner: { readonly held: T };
}
function read<T extends { readonly v: string | number }>(from: Outer<T>): string {
    return String(from.inner.held.v);
}
const held: { readonly v: number } = { v: 4660 };
console.log(read<{ readonly v: number }>({ inner: { held } }));
