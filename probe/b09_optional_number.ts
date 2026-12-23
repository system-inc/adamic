function read(from: { readonly v?: string | number }): string {
    return String(from.v);
}
const held: { readonly v?: number } = { v: 4660 };
console.log(read(held));
