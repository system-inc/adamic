function read<U extends string | number>(from: { readonly v: U }): string {
    const wide: { readonly v: string | number } = from;
    return String(wide.v);
}
console.log(read<number>({ v: 1 }));
