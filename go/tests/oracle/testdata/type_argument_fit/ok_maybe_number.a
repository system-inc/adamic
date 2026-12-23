function read<T extends { readonly v: number | undefined }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: number }>({ v: 1 }));
