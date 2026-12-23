enum Name {
    V = 'v',
}
function make<T extends { readonly v: string | number }>(from: T): T {
    return { ...from, [Name.V]: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
