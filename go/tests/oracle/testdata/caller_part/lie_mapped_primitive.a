type Loose<T> = { readonly [P in keyof T]?: T[P] };
function none<T>(): { readonly v: Loose<T> } {
    return { v: {} };
}
const got: { readonly v: string } = none<string>();
console.log(got.v.slice(0, 1));
