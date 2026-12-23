function make<T extends { readonly v: string | number }, K extends 'v'>(
    from: T,
    held: { readonly [P in K]: number },
): { readonly v?: T['v'] } {
    return held;
}
console.log((make<{ readonly v: string }, 'v'>({ v: 'hello' }, { v: 4660 }).v ?? 'none').slice(1));
