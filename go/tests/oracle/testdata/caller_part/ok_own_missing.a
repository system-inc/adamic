function make<T extends { readonly v?: string | number }>(from: T): T['v'] | undefined {
    return from.v;
}
console.log(make<{ readonly v?: string }>({}) ?? 'none');
console.log((make<{ readonly v?: string }>({ v: 'hello' }) ?? 'none').slice(1));
