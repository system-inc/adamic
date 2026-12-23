function read<T extends { readonly v: string | number }>(from: Readonly<T>): string {
    return String(from.v);
}
const one: { readonly v: number } = { v: 1 };
console.log(read<{ readonly v: number }>(one));
