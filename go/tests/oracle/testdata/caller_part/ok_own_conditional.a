function make<T extends { readonly v: string | number }>(from: T, other: T, first: boolean): T['v'] {
    return first ? from.v : other.v;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, { v: 'other' }, false).slice(1));
