function both<A extends object, B extends object>(first: A, second: B): A & B {
    return { ...first, ...second };
}
function make<T extends { readonly v: string | number }>(from: T): T {
    return both(from, { v: 4660 });
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
