function make<T extends { readonly v: readonly string[] | string }>(from: T): T['v'] {
    return from.v;
}
console.log(String(make<{ readonly v: readonly string[] }>({ v: ['a', 'b'] }).length));
