function read<U extends string | number>(from: { readonly v: U }): { readonly v: string | number } {
    return from;
}
console.log(String(read<number>({ v: 1 }).v));
