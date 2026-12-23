function read<T extends { readonly v: string | boolean | undefined }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: boolean | undefined }>({ v: true }));
