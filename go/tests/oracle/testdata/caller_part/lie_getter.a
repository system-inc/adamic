function make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
    return {
        get v() {
            return 4660;
        },
    };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
