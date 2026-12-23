function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    const other = (): T['v'] => 4660;
    return { v: other() };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
