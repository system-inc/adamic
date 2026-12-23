function make<T extends { readonly v: string | number }>(from: T): number {
    const kept: readonly T['v'][] = [from.v];
    const seen: readonly (string | number)[] = kept;
    return seen.length;
}
console.log(String(make<{ readonly v: string }>({ v: 'hello' })));
