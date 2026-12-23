function say<T extends { readonly v: { readonly a: number } | string | null }>(from: T): string {
    return from.v === null ? 'null' : 'there';
}
console.log(say<{ readonly v: { readonly a: number } | null }>({ v: null }));
