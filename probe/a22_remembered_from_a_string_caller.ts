function read<U extends string | number>(from: { readonly v: U }): string {
    const wide: { readonly v: string | number } = from;
    return String(wide.v);
}
const text: { readonly v: string } = { v: 'hello' };
const count: { readonly v: number } = { v: 4660 };
console.log(read<string>(text));
console.log(read<number>(count));
