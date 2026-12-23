function make<T extends { readonly v: string }>(from: T): T {
    return { ...from, v: 'other' };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v);
