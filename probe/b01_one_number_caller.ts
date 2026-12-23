function read<U extends string | number>(from: { readonly v: U }): string {
    const wide: { readonly v: string | number } = from;
    return String(wide.v);
}
const count: { readonly v: number } = { v: 4660 };
console.log(read<number>(count));
