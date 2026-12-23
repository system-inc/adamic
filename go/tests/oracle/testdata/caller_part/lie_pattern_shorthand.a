function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    let v: T['v'] = from.v;
    ({ v } = { v: 4660 });
    return { v };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
