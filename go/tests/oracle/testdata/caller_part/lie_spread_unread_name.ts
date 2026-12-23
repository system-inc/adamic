function make<T extends { readonly v: string | number }>(from: T, name: string): T {
    return { ...from, [name]: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, 'v').v.slice(1));
