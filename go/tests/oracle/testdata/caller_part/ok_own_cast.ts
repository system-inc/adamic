function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    return from.v as T['v'];
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
