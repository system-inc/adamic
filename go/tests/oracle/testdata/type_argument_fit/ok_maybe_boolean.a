function read<T extends { readonly v?: boolean }>(from: T): string {
    return from.v === undefined ? 'none' : String(from.v);
}
console.log(read<{ readonly v: boolean }>({ v: true }));
console.log(read<{ readonly v: boolean }>({ v: false }));
