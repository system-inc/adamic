function make<T extends { readonly v: string | number | undefined }>(from: T): T['v'] {
    return from.v;
}
const got = make<{ readonly v: string | undefined }>({ v: undefined });
console.log(got === undefined ? 'undefined' : got);
