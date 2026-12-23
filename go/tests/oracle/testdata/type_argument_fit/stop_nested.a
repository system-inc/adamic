function read<T extends { readonly held: { readonly v: string | number } }>(from: T): string {
    return String(from.held.v);
}
console.log(read<{ readonly held: { readonly v: number } }>({ held: { v: 1 } }));
