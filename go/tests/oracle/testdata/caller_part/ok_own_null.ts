function make<T extends { readonly v: string | null }>(from: T): T['v'] {
    return from.v;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
