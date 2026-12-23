function make<T extends { readonly v: { readonly a: number } | string }>(from: T): T['v'] {
    return from.v;
}
console.log(String(make<{ readonly v: { readonly a: number } }>({ v: { a: 3 } }).a));
