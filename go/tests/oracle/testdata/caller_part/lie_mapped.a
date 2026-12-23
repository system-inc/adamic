function make<T extends { readonly v: string | number }>(from: T): { readonly [P in 'v']: T[P] } {
    return { v: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
