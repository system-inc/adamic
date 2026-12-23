function make<T extends { readonly v: string | number }>(from: T): T {
    return { ...from, v: from.v };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
