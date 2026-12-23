function make<T extends { readonly v: string | number }, K extends keyof T>(
    from: T,
    name: K,
): { readonly [P in K]: T[P] } {
    return from;
}
console.log(make<{ readonly v: string }, 'v'>({ v: 'hello' }, 'v').v.slice(1));
