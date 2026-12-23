function make<T extends { readonly v: string | number }>(from: T): { readonly v: NonNullable<T['v']> } {
    return { v: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
