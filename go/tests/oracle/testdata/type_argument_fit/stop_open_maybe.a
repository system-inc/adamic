function read<U extends string | number>(from: { readonly v: U | undefined }): string {
    const wide: { readonly v: string | number | undefined } = from;
    return String(wide.v);
}
console.log(read<number>({ v: 1 }));
