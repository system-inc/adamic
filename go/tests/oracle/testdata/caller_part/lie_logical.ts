function make<T extends { readonly v: string | number | undefined }>(from: T): { readonly v: T['v'] } {
    let made: T['v'] = from.v;
    made ??= 4660;
    return { v: made };
}
console.log((make<{ readonly v: string | undefined }>({ v: undefined }).v ?? 'none').slice(1));
