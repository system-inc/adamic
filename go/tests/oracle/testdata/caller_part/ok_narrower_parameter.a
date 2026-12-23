function inner<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    return { v: from.v };
}
function outer<U extends { readonly v: string }>(from: U): { readonly v: U['v'] } {
    return inner(from);
}
console.log(outer<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
