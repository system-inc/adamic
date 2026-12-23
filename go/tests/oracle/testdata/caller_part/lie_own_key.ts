function make<T extends { readonly v: string | number }, K extends 'v'>(from: T, key: K): T[K] {
    return 4660;
}
console.log(make<{ readonly v: string }, 'v'>({ v: 'hello' }, 'v').slice(1));
