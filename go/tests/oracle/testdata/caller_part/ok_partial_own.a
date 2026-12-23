function some<T extends { readonly v: string }>(from: T): Partial<T> {
    return from;
}
console.log((some<{ readonly v: string }>({ v: 'hello' }).v ?? 'none').slice(1));
