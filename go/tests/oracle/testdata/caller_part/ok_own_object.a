interface Named {
    readonly name: string;
}
function make<T extends { readonly v: Named | string }>(from: T): T['v'] {
    return from.v;
}
console.log(make<{ readonly v: Named }>({ v: { name: 'hello' } }).name.slice(1));
