function none<T>(): { readonly v: Partial<T> } {
    return { v: {} };
}
function outer<T>(): { readonly v: Partial<T> } {
    return none<T>();
}
const got: { readonly v: string } = outer<string>();
console.log(got.v.slice(0, 1));
