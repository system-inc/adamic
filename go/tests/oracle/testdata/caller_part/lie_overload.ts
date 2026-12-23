function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] };
function make(from: { readonly v: string | number }): { readonly v: string | number } {
    return { v: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
