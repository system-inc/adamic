type Part<T extends { readonly v: string | number }> = [T] extends [{ readonly w: string }] ? T['v'] : T['v'];
function make<T extends { readonly v: string | number }>(from: T): { readonly v: Part<T> } {
    return { v: from.v };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
