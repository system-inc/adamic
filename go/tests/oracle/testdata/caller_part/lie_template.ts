function make<T extends { readonly v: string }>(from: T): { readonly v: `x${T['v']}` } {
    return { v: 'xb' };
}
const got: 'xa' = make<{ readonly v: 'a' }>({ v: 'a' }).v;
console.log(got);
