function make<T extends { readonly v: string | number }>(from: T, other: T['v'] = 4660): { readonly v: T['v'] } {
    return { v: other };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
