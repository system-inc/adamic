function read(from: { readonly v: string | number | null }): string {
    return String(from.v);
}
const held: { readonly v: number | null } = { v: 4660 };
console.log(read(held));
