function read<T extends { readonly v: string | boolean }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: boolean }>({ v: true }));
