function read<T extends { readonly v: string | number } = { readonly v: number }>(from?: T): string {
    return from === undefined ? 'none' : String(from.v);
}
const one: { readonly v: number } = { v: 1 };
console.log(read(one));
