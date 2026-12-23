function inner<T extends { readonly v: string | number }>(from: T): T['v'] {
    return from.v;
}
function outer<U extends { readonly v: string | number }>(from: U): U['v'] {
    return inner<U>(from);
}
console.log(outer<{ readonly v: string }>({ v: 'hello' }).slice(1));
