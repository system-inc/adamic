function make<T extends { readonly v?: string | number }>(from: T): T {
    return { v: 4660, ...from };
}
const made = make<{ readonly v?: string }>({});
console.log(made.v === undefined ? 'none' : made.v.slice(1));
