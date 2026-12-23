function make<T extends { readonly v: string | number }>(from: T): T['v'] {
    let made: T['v'] = from.v;
    made += 'x';
    return made;
}
console.log(String(make<{ readonly v: number }>({ v: 7 }) + 1));
