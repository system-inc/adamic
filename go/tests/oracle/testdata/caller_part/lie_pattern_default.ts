function make<T extends { readonly v?: string | number }>(from: T): { readonly v: T['v'] } {
    const { v = 4660 } = from;
    return { v };
}
console.log(make<{ readonly v?: string }>({}).v?.slice(1) ?? 'none');
