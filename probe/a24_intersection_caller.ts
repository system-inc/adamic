function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
const held: { readonly v: number } & { readonly name: string } = { v: 4660, name: 'a' };
console.log(read<{ readonly v: number } & { readonly name: string }>(held));
