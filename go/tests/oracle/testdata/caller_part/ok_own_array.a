function make<T extends { readonly v: string | number }>(from: T): readonly T['v'][] {
    return [from.v, from.v];
}
console.log(
    make<{ readonly v: string }>({ v: 'hello' })
        .map((text) => text.slice(1))
        .join(' '),
);
