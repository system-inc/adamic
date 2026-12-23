function make<T extends { readonly v: string }>(from: T): T {
    return { ...from, extra: 4660 };
}
console.log(make<{ readonly v: string; readonly extra: string }>({ v: 'hello', extra: 'more' }).extra.slice(1));
