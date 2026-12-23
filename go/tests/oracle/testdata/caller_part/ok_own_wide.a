function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    return from.v;
}
console.log(String(make<{ readonly v: string | number }>({ v: 7 })));
console.log(String(make<{ readonly v: string | number }>({ v: 'hello' })));
