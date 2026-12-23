function read<T extends { readonly v: string | number | undefined }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: number | undefined }>({ v: 1 }));
