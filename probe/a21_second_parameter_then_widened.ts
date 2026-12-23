function read<U extends string | number, T extends { readonly v: U }>(from: T): string {
    const wide: { readonly v: string | number } = from;
    return String(wide.v);
}
const held: { readonly v: number } = { v: 4660 };
console.log(read<number, { readonly v: number }>(held));
