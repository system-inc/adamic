function make<T extends { readonly v: string | number }>(from: T, none: T | undefined): T['v'] {
    return (none ?? from).v;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, undefined).slice(1));
