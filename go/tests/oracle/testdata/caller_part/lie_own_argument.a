function same<U>(value: U): U {
    return value;
}
function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    return same<T['v']>(4660);
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
