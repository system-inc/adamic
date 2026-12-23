function make<T extends { readonly v: string }>(from: T): T {
    return { extra: 4660, ...from };
}
const made = make<{ readonly v: string; readonly extra?: string }>({ v: 'hello' });
console.log(made.extra === undefined ? 'none' : made.extra.slice(1));
