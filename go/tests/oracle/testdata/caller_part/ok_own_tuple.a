function make<T extends { readonly v: readonly [string, number] | string }>(from: T): T['v'] {
    return from.v;
}
console.log(make<{ readonly v: readonly [string, number] }>({ v: ['hello', 1] })[0].slice(1));
