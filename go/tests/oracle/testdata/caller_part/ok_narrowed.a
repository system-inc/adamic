function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    if(typeof from.v === 'string') return { v: from.v };
    return { v: from.v };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
