function make<T extends { readonly v: string | number }, K extends 'v'>(from: T, name: K): Pick<T, K> {
    return from;
}
console.log(make<{ readonly v: string }, 'v'>({ v: 'hello' }, 'v').v.slice(1));
