function make<T extends { readonly v: string | number }>(from: T, patch: { readonly v: number }): T {
    return { ...from, ...patch };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, { v: 4660 }).v.slice(1));
