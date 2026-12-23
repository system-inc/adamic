type Flags<T> = { readonly [P in keyof T]?: boolean };
function none<T>(): { readonly v: Flags<T> } {
    return { v: {} };
}
const got: { readonly v: string } = none<string>();
console.log(got.v.slice(0, 1));
