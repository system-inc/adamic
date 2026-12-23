function plain(from: { readonly v: string | number }): string {
    return String(from.v);
}
function read<U extends string | number>(from: { readonly v: U }): string {
    return plain(from);
}
const count: { readonly v: number } = { v: 4660 };
console.log(read<number>(count));
