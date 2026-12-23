function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    return { ...from };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
