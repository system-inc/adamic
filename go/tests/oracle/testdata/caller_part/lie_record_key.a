function make<T extends { readonly v: string | number }, K extends 'v'>(from: T, name: K): Record<K, T['v']> {
    return { v: 4660 };
}
console.log(make<{ readonly v: string }, 'v'>({ v: 'hello' }, 'v').v.slice(1));
