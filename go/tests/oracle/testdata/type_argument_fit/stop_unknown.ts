function read<T extends { readonly v: unknown }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: number }>({ v: 1 }));
