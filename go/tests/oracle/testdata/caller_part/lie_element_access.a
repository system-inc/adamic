function make<T extends { readonly v: readonly (string | number)[] }>(from: T): { readonly w: T['v'][number] } {
    return { w: 4660 };
}
console.log(make<{ readonly v: readonly string[] }>({ v: ['hello'] }).w.slice(1));
