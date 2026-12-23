type Part<T extends { readonly v: string | number }> = [T] extends [{ readonly w: string }] ? string | number : T['v'];
function make<T extends { readonly v: string | number }>(from: T): { readonly v: Part<T> } {
    return { v: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
