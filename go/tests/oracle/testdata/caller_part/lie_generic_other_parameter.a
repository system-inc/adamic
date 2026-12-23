function make<T extends { readonly v: string | number }, U extends { readonly v: string | number }>(
    from: T,
    other: U,
): { readonly v: T['v'] } {
    const made: U['v'] = other.v;
    return { v: made };
}
console.log(make<{ readonly v: string }, { readonly v: number }>({ v: 'hello' }, { v: 4660 }).v.slice(1));
