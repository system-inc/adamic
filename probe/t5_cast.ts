function make<T extends { readonly v: string | number }>(from: T, given: string | number): T['v'] {
    return given as T['v'];
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, 4660).slice(1));
