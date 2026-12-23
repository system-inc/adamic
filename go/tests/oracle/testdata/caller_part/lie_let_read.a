function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    let made: string | number = from.v;
    made = 4660;
    return { v: made };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
