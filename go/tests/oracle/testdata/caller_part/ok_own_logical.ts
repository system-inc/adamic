function make<T extends { readonly v: string | number }>(from: T, other: T): T['v'] {
    return from.v || other.v;
}
console.log(make<{ readonly v: string }>({ v: '' }, { v: 'other' }).slice(1));
