function make<T extends { readonly v?: string | number }>(from: T, defaults: { readonly v: number }): T {
    return { ...defaults, ...from };
}
const made = make<{ readonly v?: string }>({}, { v: 4660 });
console.log(made.v === undefined ? 'none' : made.v.slice(1));
