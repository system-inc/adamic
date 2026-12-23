class Box<T extends { readonly v: string | number }> {
    readonly held: T['v'] = 4660;
}
console.log(new Box<{ readonly v: string }>().held.slice(1));
