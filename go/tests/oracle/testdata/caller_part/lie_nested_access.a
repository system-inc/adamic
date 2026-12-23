function make<T extends { readonly v: { readonly w: string | number } }>(from: T): { readonly w: T['v']['w'] } {
    return { w: 4660 };
}
console.log(make<{ readonly v: { readonly w: string } }>({ v: { w: 'hello' } }).w.slice(1));
