function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] };
function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    return { v: from.v };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
