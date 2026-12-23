function make<T extends { readonly v: string | number }>(from: T): T {
    const v = 4660;
    return { ...from, v };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
