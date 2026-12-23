const key = 'v';
function make<T extends { readonly v: string | number }>(from: T): T {
    return { ...from, [key]: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
