function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    return 4660;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
