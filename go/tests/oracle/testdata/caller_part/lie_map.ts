function make<T extends { readonly v: string | number }>(from: T): ReadonlyMap<string, T['v']> {
    const kept = new Map<string, T['v']>();
    kept.set('a', 4660);
    return kept;
}
console.log((make<{ readonly v: string }>({ v: 'hello' }).get('a') ?? 'none').slice(1));
