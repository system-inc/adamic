function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    let made: T['v'] = from.v;
    [made] = [4660];
    return made;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
