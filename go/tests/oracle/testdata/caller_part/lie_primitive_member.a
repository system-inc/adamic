function make<T extends { readonly v: string | number }>(from: T): { readonly length: T['v'] } {
    return 'hello';
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).length.slice(1));
