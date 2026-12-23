function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    return { v: [4660].reduce<T['v']>((kept, next) => next, from.v) };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
