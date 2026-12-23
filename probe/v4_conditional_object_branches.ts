type Boxed<T extends { readonly v: string | number }> = [T] extends [{ readonly w: string }]
    ? { readonly held: T['v'] }
    : { readonly held: T['v']; readonly more?: number };
function make<T extends { readonly v: string | number }>(from: T): Boxed<T> {
    return { held: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).held.slice(1));
