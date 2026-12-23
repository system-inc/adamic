function make<T extends { readonly v: string | number }>(from: T): { readonly v: Exclude<T['v'], undefined> } {
    return { v: 4660 as unknown as Exclude<T['v'], undefined> };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
