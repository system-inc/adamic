function read<T extends { readonly v: boolean | undefined }>(from: T): string {
    return from.v === undefined ? 'none' : String(from.v);
}
console.log(read<{ readonly v: boolean }>({ v: true }) + read<{ readonly v: boolean }>({ v: false }));
