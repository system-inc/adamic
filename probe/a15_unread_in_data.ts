function read<T extends { readonly v: string | number }>(from: { readonly held: T }): string {
    return String(from.held.v);
}
const held: { readonly v: number } = { v: 4660 };
console.log(read<{ readonly v: number }>({ held }));
