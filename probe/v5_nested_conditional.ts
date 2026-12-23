type Inner<T extends { readonly v: string | number }> = [T] extends [{ readonly a: string }] ? T['v'] : T['v'];
type Outer<T extends { readonly v: string | number }> = [T] extends [{ readonly b: string }] ? Inner<T> : Inner<T>;
function make<T extends { readonly v: string | number }>(from: T): { readonly v: Outer<T> } {
    return { v: 4660 };
}
console.log(make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
