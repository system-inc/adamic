function make<T extends { readonly v: string | number }>(from: T): T {
    return { ...from, v: 4660 };
}
console.log(String(make<{ readonly v: string | number }>({ v: 'hello' }).v));
