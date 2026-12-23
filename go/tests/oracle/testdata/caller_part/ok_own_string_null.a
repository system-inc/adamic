function make<T extends { readonly v: string | number | null }>(from: T): T['v'] {
    return from.v;
}
const got = make<{ readonly v: string | null }>({ v: null });
console.log(got === null ? 'null' : got);
