function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    const made: T['v'] = 4660;
    return made;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
