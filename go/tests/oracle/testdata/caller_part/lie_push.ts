function make<T extends { readonly v: string | number }>(from: T): readonly T['v'][] {
    const kept: T['v'][] = [from.v];
    kept.push(4660);
    return kept;
}
console.log(
    make<{ readonly v: string }>({ v: 'hello' })
        .map((text) => text.slice(1))
        .join(' '),
);
