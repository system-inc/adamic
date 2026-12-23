function make<T extends { readonly v: string | number }>(from: T): readonly T['v'][] {
    const kept: T['v'][] = [from.v];
    const more = [4660];
    kept.push(...more);
    return kept;
}
console.log(
    make<{ readonly v: string }>({ v: 'hello' })
        .map((text) => text.slice(1))
        .join(' '),
);
